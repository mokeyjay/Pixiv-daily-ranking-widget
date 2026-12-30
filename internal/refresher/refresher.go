// Package refresher 负责定时更新排行榜，并自动修复缺失的图片。
package refresher

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"runtime/debug"
	"sync"
	"time"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/config"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/imagehost"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/pixiv"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/store"
)

const (
	concurrency       = 4                  // 同时处理的图片数量
	attempts          = 3                  // 单个操作的最大尝试次数
	hostFailureLimit  = 3                  // 图床连续失败多少次后，本轮不再使用
	runTimeout        = 30 * time.Minute   // 单轮刷新的时间上限，避免意外卡死
	progressSaveEvery = 10                 // 每上传多少张图片保存一次进度
	imageGracePeriod  = 24 * time.Hour     // 图片下榜后的保留时间，照顾仍打开着的旧页面
	retiredMaxAge     = 7 * 24 * time.Hour // 下榜图片持续无法删除时，超过此时间便放弃
	minBackoff        = time.Minute
	maxBackoff        = time.Hour
)

// Source 是排行榜的数据来源。
type Source interface {
	LatestDate(ctx context.Context, rankingType string) (string, error)
	Ranking(ctx context.Context, rankingType string, limit int) (*pixiv.Ranking, error)
	Download(ctx context.Context, url string) ([]byte, error)
}

// Refresher 更新排行榜。
type Refresher struct {
	cfg    *config.Config
	store  *store.Store
	source Source
	hosts  []imagehost.Host

	now        func() time.Time
	retryDelay time.Duration
}

// New 创建 Refresher。
func New(cfg *config.Config, st *store.Store, source Source, hosts []imagehost.Host) *Refresher {
	return &Refresher{
		cfg: cfg, store: st, source: source, hosts: hosts,
		now: time.Now, retryDelay: 2 * time.Second,
	}
}

// Loop 持续更新排行榜，直到 ctx 结束。
// 成功后按固定间隔检查，失败后按指数退避重试。
func (r *Refresher) Loop(ctx context.Context) {
	failures := 0
	for {
		err := r.Run(ctx)
		if ctx.Err() != nil {
			return
		}

		delay := r.cfg.RefreshInterval
		switch {
		case err == nil:
			failures = 0
		case errors.Is(err, store.ErrLocked):
			delay = minBackoff
			slog.Info("另一个进程正在刷新，稍后再检查")
		default:
			failures++
			delay = backoff(failures)
			slog.Error("刷新失败，稍后重试", "error", err, "failures", failures, "retry_in", delay.Round(time.Second))
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

// backoff 返回第 n 次连续失败后的等待时间，带有 ±20% 的随机抖动。
func backoff(n int) time.Duration {
	d := maxBackoff
	if n < 7 {
		d = min(minBackoff<<(n-1), maxBackoff)
	}
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}

// Run 执行一轮刷新：需要时抓取新排行榜，并补齐尚未托管成功的图片。
// 仍有图片缺失时会返回错误，但此时新数据已经可用（缺失的图片使用反代地址）。
func (r *Refresher) Run(ctx context.Context) (err error) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("刷新时发生 panic", "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()

	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()

	unlock, err := r.store.Lock()
	if err != nil {
		return err
	}
	defer unlock()

	old := r.store.State()
	next, err := r.plan(ctx, old)
	if err != nil {
		return err
	}
	if next == nil {
		slog.Debug("排行榜已是最新")
		return nil
	}

	missing, err := r.fillImages(ctx, next)
	if err != nil {
		return err
	}
	next.UpdatedAt = r.now()
	next.Retired = r.retire(ctx, old, next)
	if err := r.store.SaveState(next); err != nil {
		return fmt.Errorf("保存排行榜: %w", err)
	}
	r.store.ClearProgress()
	slog.Info("排行榜已更新", "date", next.Date, "count", len(next.Items), "missing", missing)

	r.cleanLocal(old, next)

	if missing > 0 {
		return fmt.Errorf("有 %d 张图片未能托管，暂时使用反代地址", missing)
	}
	return nil
}

// plan 判断这一轮要做什么。返回 nil 表示什么都不用做，
// 否则返回新的排行榜，其中 Image 为空的条目需要处理图片。
func (r *Refresher) plan(ctx context.Context, old *store.State) (*store.State, error) {
	session := pixiv.SessionID(r.cfg.Session)
	fetch := old == nil || old.Type != r.cfg.RankingType || old.Limit < r.cfg.Limit || old.Session != session

	// 排行榜在日本时间次日中午左右发布，拿到昨天的数据就不必再问了。
	yesterday := r.now().In(pixiv.JST).AddDate(0, 0, -1).Format(time.DateOnly)
	if !fetch && old.Date < yesterday {
		latest, err := r.source.LatestDate(ctx, r.cfg.RankingType)
		if err != nil {
			return nil, err
		}
		fetch = latest > old.Date
		if !fetch {
			slog.Debug("新的排行榜尚未发布", "current", old.Date)
		}
	}

	if fetch {
		slog.Info("开始获取排行榜", "limit", r.cfg.Limit, "type", r.cfg.RankingType)
		ranking, err := r.source.Ranking(ctx, r.cfg.RankingType, r.cfg.Limit)
		if err != nil {
			return nil, err
		}
		next := &store.State{Date: ranking.Date, Type: r.cfg.RankingType, Limit: r.cfg.Limit, Session: session}
		for _, artwork := range ranking.Artworks {
			next.Items = append(next.Items, store.Item{Artwork: artwork})
		}
		r.reuseImages(old, next)
		return next, nil
	}

	broken := 0
	for _, item := range old.Items {
		if !r.usable(item.Image) {
			broken++
		}
	}
	if broken == 0 {
		return nil, nil
	}
	slog.Info("开始修复缺失的图片", "count", broken)
	next := *old
	next.Items = append([]store.Item(nil), old.Items...)
	for i := range next.Items {
		next.Items[i].Image = store.Ref{}
	}
	r.reuseImages(old, &next)
	return &next, nil
}

// reuseImages 复用已经托管过的图片：同一作品常常连续几天上榜，上一轮也可能中途失败。
func (r *Refresher) reuseImages(old, next *store.State) {
	known := r.store.Progress()
	if old != nil {
		for _, item := range old.Items {
			if r.usable(item.Image) {
				known[item.SourceURL] = item.Image
			}
		}
	}
	for i := range next.Items {
		item := &next.Items[i]
		if ref := known[item.SourceURL]; r.usable(ref) {
			item.Image = ref
		} else if first := r.hosts[0]; first.Name() == config.HostLocal && first.Valid(imageName(item.SourceURL)) {
			item.Image = store.Ref{Host: first.Name(), Value: imageName(item.SourceURL)}
		}
	}
}

// usable 判断图片是否仍然可用：所在图床仍处于启用状态，且图床认可它。
func (r *Refresher) usable(ref store.Ref) bool {
	if ref.Value == "" {
		return false
	}
	for _, host := range r.hosts {
		if host.Name() == ref.Host {
			return host.Valid(ref.Value)
		}
	}
	return false
}

// fillImages 并发处理所有缺失的图片，返回仍然缺失的数量。
// 单张图片失败不影响其他图片，只有 ctx 结束时才返回错误。
func (r *Refresher) fillImages(ctx context.Context, state *store.State) (missing int, err error) {
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		pool     = newHostPool(r.hosts)
		slots    = make(chan struct{}, concurrency)
		progress = r.store.Progress()
		uploaded = 0
	)

	for i := range state.Items {
		item := &state.Items[i]
		if item.Image.Value != "" {
			continue
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			ref, err := r.hostImage(ctx, pool, item.SourceURL)

			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				missing++
				slog.Warn("图片处理失败", "url", item.SourceURL, "error", err)
				return
			}
			item.Image = ref
			progress[item.SourceURL] = ref
			if uploaded++; uploaded%progressSaveEvery == 0 {
				r.saveProgress(progress)
			}
		})
	}
	wg.Wait()

	if ctx.Err() != nil {
		r.saveProgress(progress)
		return missing, fmt.Errorf("刷新被中断: %w", context.Cause(ctx))
	}
	return missing, nil
}

func (r *Refresher) saveProgress(progress map[string]store.Ref) {
	if err := r.store.SaveProgress(maps.Clone(progress)); err != nil {
		slog.Warn("保存上传进度失败", "error", err)
	}
}

// hostImage 下载、校验、压缩并上传一张图片。
func (r *Refresher) hostImage(ctx context.Context, pool *hostPool, sourceURL string) (ref store.Ref, err error) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("处理图片时发生 panic", "url", sourceURL, "panic", p, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", p)
		}
	}()

	if pool.empty() {
		return ref, errors.New("没有可用的图床")
	}

	var data []byte
	err = r.retry(ctx, func() error {
		raw, err := r.source.Download(ctx, sourceURL)
		if err != nil {
			return err
		}
		data, err = processImage(raw, r.cfg.Compress)
		return err
	})
	if err != nil {
		return ref, fmt.Errorf("下载: %w", err)
	}

	var errs []error
	name := imageName(sourceURL)
	for _, host := range r.hosts {
		if !pool.available(host) {
			continue
		}
		var value string
		err := r.retry(ctx, func() (err error) {
			value, err = host.Upload(ctx, name, data)
			return err
		})
		if ctx.Err() == nil {
			pool.report(host, err)
		}
		if err == nil {
			return store.Ref{Host: host.Name(), Value: value}, nil
		}
		errs = append(errs, fmt.Errorf("上传到 %s: %w", host.Name(), err))
	}
	if len(errs) == 0 {
		return ref, errors.New("没有可用的图床")
	}
	return ref, errors.Join(errs...)
}

// retry 执行 fn，失败后等待并重试。明确无法恢复的错误会立即返回。
func (r *Refresher) retry(ctx context.Context, fn func() error) error {
	var err error
	for n := range attempts {
		if n > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(r.retryDelay << (n - 1)):
			}
		}
		if err = fn(); err == nil || permanent(err) {
			return err
		}
	}
	return err
}

func permanent(err error) bool {
	if _, ok := errors.AsType[*imagehost.PermanentError](err); ok {
		return true
	}
	status, ok := errors.AsType[*pixiv.StatusError](err)
	return ok && (status.Code == 403 || status.Code == 404)
}

// retire 登记刚下榜的图片，并从图床删除保留期已过的图片，返回仍需等待的部分。
//
// 只处理本程序自己上传过的图片，不会遍历图床，因此不会误删其他文件。
func (r *Refresher) retire(ctx context.Context, old, next *store.State) []store.Retired {
	if !r.cfg.ClearOverdue {
		return nil
	}
	removers := map[string]imagehost.Remover{}
	for _, host := range r.hosts {
		if remover, ok := host.(imagehost.Remover); ok {
			removers[host.Name()] = remover
		}
	}

	seen := map[store.Ref]bool{}
	for _, item := range next.Items {
		seen[item.Image] = true
	}
	var candidates []store.Retired
	add := func(image store.Ref, at time.Time) {
		// 图床已停用，或地址不属于当前配置时，没有办法也不应该去删除
		if removers[image.Host] != nil && !seen[image] && r.usable(image) {
			seen[image] = true
			candidates = append(candidates, store.Retired{Image: image, At: at})
		}
	}
	if old != nil {
		for _, retired := range old.Retired {
			add(retired.Image, retired.At)
		}
		for _, item := range old.Items {
			add(item.Image, r.now())
		}
	}
	// 上一轮中断前已经上传、但这一轮不再需要的图片
	for _, image := range r.store.Progress() {
		add(image, r.now())
	}

	var waiting []store.Retired
	removed := 0
	for _, retired := range candidates {
		age := r.now().Sub(retired.At)
		if age < imageGracePeriod {
			waiting = append(waiting, retired)
			continue
		}
		if err := removers[retired.Image.Host].Remove(ctx, retired.Image.Value); err != nil {
			slog.Warn("删除过期图片失败", "host", retired.Image.Host, "image", retired.Image.Value, "error", err)
			if age < retiredMaxAge {
				waiting = append(waiting, retired)
			}
			continue
		}
		removed++
	}
	if removed > 0 {
		slog.Info("已从图床删除过期图片", "count", removed)
	}
	return waiting
}

// cleanLocal 清理下榜的本地图片。先刷新刚下榜图片的修改时间，使保留期从现在开始计算。
func (r *Refresher) cleanLocal(old, next *store.State) {
	if !r.cfg.ClearOverdue {
		return
	}
	keep := map[string]bool{}
	for _, item := range next.Items {
		if item.Image.Host == config.HostLocal {
			keep[item.Image.Value] = true
		}
	}
	if old != nil {
		for _, item := range old.Items {
			if item.Image.Host == config.HostLocal && !keep[item.Image.Value] {
				r.store.TouchImage(item.Image.Value)
			}
		}
	}
	removed, err := r.store.CleanImages(keep, imageGracePeriod)
	if err != nil {
		slog.Warn("清理过期图片失败", "error", err)
	}
	if removed > 0 {
		slog.Info("已清理过期图片", "count", removed)
	}
}

// hostPool 记录一轮刷新中各图床的健康状况，熔断持续失败的图床。
type hostPool struct {
	mu       sync.Mutex
	failures map[string]int
	down     map[string]bool
	total    int
}

func newHostPool(hosts []imagehost.Host) *hostPool {
	return &hostPool{failures: map[string]int{}, down: map[string]bool{}, total: len(hosts)}
}

func (p *hostPool) available(host imagehost.Host) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.down[host.Name()]
}

func (p *hostPool) empty() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.down) >= p.total
}

func (p *hostPool) report(host imagehost.Host, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	name := host.Name()
	if err == nil {
		p.failures[name] = 0
		return
	}
	p.failures[name]++
	if !p.down[name] && (permanent(err) || p.failures[name] >= hostFailureLimit) {
		p.down[name] = true
		slog.Warn("图床不可用，本轮不再使用", "host", name, "error", err)
	}
}
