package refresher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/config"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/imagehost"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/pixiv"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/store"
)

func testJPEG(quality int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := range 64 * 64 {
		img.Set(i%64, i/64, color.RGBA{uint8(i * 7), uint8(i * 13), uint8(i), 255})
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, &jpeg.Options{Quality: quality})
	return b.Bytes()
}

type fakeSource struct {
	mu        sync.Mutex
	date      string
	ids       []int64
	err       error
	image     func(url string) ([]byte, error)
	latest    int
	rankings  int
	downloads map[string]int
}

func (f *fakeSource) LatestDate(context.Context, string) (string, error) {
	f.latest++
	return f.date, f.err
}

func (f *fakeSource) Ranking(_ context.Context, _ string, limit int) (*pixiv.Ranking, error) {
	f.rankings++
	if f.err != nil {
		return nil, f.err
	}
	r := &pixiv.Ranking{Date: f.date}
	for i, id := range f.ids[:min(limit, len(f.ids))] {
		r.Artworks = append(r.Artworks, pixiv.Artwork{ID: id, Rank: i + 1, SourceURL: fmt.Sprintf("https://i.pximg.net/%d_p0.jpg", id)})
	}
	return r, nil
}

func (f *fakeSource) Download(_ context.Context, url string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.downloads[url]++
	if f.image != nil {
		return f.image(url)
	}
	return testJPEG(95), nil
}

func (f *fakeSource) total() int {
	n := 0
	for _, c := range f.downloads {
		n += c
	}
	return n
}

type fakeHost struct {
	mu    sync.Mutex
	name  string
	calls int
	err   error
	hook  func(n int)

	removed   []string
	removeErr error
}

func (h *fakeHost) Name() string { return h.name }
func (h *fakeHost) Valid(value string) bool {
	return strings.HasPrefix(value, "https://img.example/")
}
func (h *fakeHost) Remove(_ context.Context, value string) error {
	h.removed = append(h.removed, value)
	return h.removeErr
}
func (h *fakeHost) Upload(_ context.Context, name string, _ []byte) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls++
	if h.hook != nil {
		h.hook(h.calls)
	}
	if h.err != nil {
		return "", h.err
	}
	return "https://img.example/" + name, nil
}

type fixture struct {
	*Refresher
	src *fakeSource
	dir string
}

// 当前时间固定为日本时间 12 月 25 日 13 点，此时最新一期是 24 日。
func setup(t *testing.T, hosts ...imagehost.Host) *fixture {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Limit: 5, Compress: true, ClearOverdue: true, RefreshInterval: time.Hour, ImageHosting: []string{"local"}}
	if hosts == nil {
		if hosts, err = imagehost.New(cfg, st); err != nil {
			t.Fatal(err)
		}
	}
	src := &fakeSource{date: "2026-12-24", ids: []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, downloads: map[string]int{}}
	r := New(cfg, st, src, hosts)
	r.retryDelay = 0
	r.now = func() time.Time { return time.Date(2026, 12, 25, 13, 0, 0, 0, pixiv.JST) }
	return &fixture{r, src, dir}
}

func (f *fixture) run(t *testing.T) *store.State {
	t.Helper()
	if err := f.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	return f.store.State()
}

func TestFirstRunThenIdle(t *testing.T) {
	f := setup(t)
	s := f.run(t)
	if s.Date != "2026-12-24" || len(s.Items) != 5 || s.Items[0].ID != 1 || s.Items[4].ID != 5 {
		t.Fatalf("结果不符合预期: %+v", s)
	}
	for _, item := range s.Items {
		if item.Image.Host != "local" || !f.store.HasImage(item.Image.Value) {
			t.Errorf("图片未保存: %+v", item.Image)
		}
	}
	f.run(t)
	if f.src.rankings != 1 || f.src.latest != 0 || f.src.total() != 5 {
		t.Errorf("数据已是最新时不应访问网络: %+v", f.src)
	}
}

func TestNewDayReusesImages(t *testing.T) {
	f := setup(t)
	f.run(t)
	f.now = func() time.Time { return time.Date(2026, 12, 26, 1, 0, 0, 0, pixiv.JST) }

	// 新一期尚未发布：只问一次日期
	f.run(t)
	if f.src.latest != 1 || f.src.rankings != 1 {
		t.Fatalf("尚未发布时不应重新抓取: %+v", f.src)
	}
	// 发布后只下载新上榜的作品
	f.src.date, f.src.ids = "2026-12-25", []int64{6, 1, 2, 3, 4}
	s := f.run(t)
	if s.Date != "2026-12-25" || s.Items[0].ID != 6 || f.src.total() != 6 {
		t.Errorf("应当只新下载 1 张图片，共下载 %d 次: %+v", f.src.total(), s)
	}
}

func TestKeepsOldDataWhenPixivDown(t *testing.T) {
	f := setup(t)
	f.run(t)
	f.now = func() time.Time { return time.Date(2026, 12, 30, 13, 0, 0, 0, pixiv.JST) }
	f.src.err = errors.New("网络错误")
	if err := f.Run(context.Background()); err == nil {
		t.Fatal("应当返回错误，以便退避重试")
	}
	if s := f.store.State(); s == nil || s.Date != "2026-12-24" {
		t.Errorf("应当继续使用旧数据: %+v", s)
	}
}

func TestConfigChangeTriggersFetch(t *testing.T) {
	f := setup(t)
	f.run(t)
	f.cfg.Limit = 8
	if s := f.run(t); len(s.Items) != 8 || f.src.total() != 8 {
		t.Errorf("调大 limit 后应当只补充 3 张，实际 %d 张，下载 %d 次", len(s.Items), f.src.total())
	}
	f.cfg.RankingType = "manga"
	if s := f.run(t); s.Type != "manga" {
		t.Errorf("更换类型后应当重新抓取: %+v", s)
	}
	for _, session := range []string{"1_a", "1_b", ""} {
		before := f.src.rankings
		f.cfg.Session = session
		f.run(t)
		if s := f.run(t); f.src.rankings != before+1 || strings.Contains(s.Session, "1_") {
			t.Errorf("登录会话变更为 %q 后应当重新抓取一次，且不保存它的值: %d 次 %q", session, f.src.rankings-before, s.Session)
		}
	}
}

func TestRepairsMissingImages(t *testing.T) {
	f := setup(t)
	bad := "https://i.pximg.net/2_p0.jpg"
	f.src.image = func(url string) ([]byte, error) {
		if url == bad {
			return testJPEG(95)[:500], nil // 损坏的图片
		}
		return testJPEG(95), nil
	}
	if err := f.Run(context.Background()); err == nil {
		t.Fatal("有图片缺失时应当返回错误")
	}
	s := f.store.State()
	if len(s.Items) != 5 || s.Items[1].Image.Value != "" || s.Items[0].Image.Value == "" {
		t.Fatalf("单张失败不应影响其他图片: %+v", s)
	}
	if f.src.downloads[bad] != attempts {
		t.Errorf("应当重试 %d 次，实际 %d 次", attempts, f.src.downloads[bad])
	}

	// 恢复后自动补齐，且不重新抓取排行榜、不重复下载其他图片
	f.src.image = nil
	before := f.src.total()
	if s = f.run(t); s.Items[1].Image.Value == "" || f.src.total() != before+1 || f.src.rankings != 1 {
		t.Errorf("应当只补齐缺失的图片: %+v", s)
	}

	// 本地文件被误删后自动恢复
	path, _ := f.store.ImagePath(s.Items[3].Image.Value)
	os.Remove(path)
	if s = f.run(t); !f.store.HasImage(s.Items[3].Image.Value) || f.src.total() != before+2 {
		t.Error("被删除的本地图片应当自动恢复")
	}
}

func TestHostFallbackAndBreaker(t *testing.T) {
	bad, good := &fakeHost{name: "bad", err: errors.New("超时")}, &fakeHost{name: "good"}
	f := setup(t, bad, good)
	f.cfg.Limit = 12
	s := f.run(t)
	for _, item := range s.Items {
		if item.Image.Host != "good" {
			t.Errorf("应当改用下一个图床: %+v", item.Image)
		}
	}
	// 熔断前最多有 hostFailureLimit 次失败，加上当时正在进行的并发请求
	if most := (hostFailureLimit + concurrency) * attempts; bad.calls > most || good.calls != 12 {
		t.Errorf("故障图床调用了 %d 次（上限 %d），正常图床 %d 次", bad.calls, most, good.calls)
	}
}

func TestPermanentErrorIsNotRetried(t *testing.T) {
	host := &fakeHost{name: "s3", err: &imagehost.PermanentError{Err: errors.New("密钥无效")}}
	f := setup(t, host)
	f.cfg.Limit = 12
	if err := f.Run(context.Background()); err == nil {
		t.Fatal("应当返回错误")
	}
	if host.calls > concurrency || f.src.total() > concurrency*2 {
		t.Errorf("密钥无效时应当立即熔断，实际上传 %d 次、下载 %d 次", host.calls, f.src.total())
	}
	if s := f.store.State(); len(s.Items) != 12 {
		t.Errorf("即使图床全部不可用也应当有数据可展示: %+v", s)
	}
}

func TestResumeAfterInterruption(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	host := &fakeHost{name: "s3", hook: func(n int) {
		if n == 6 {
			cancel()
		}
	}}
	f := setup(t, host)
	f.cfg.Limit = 12
	if err := f.Run(ctx); err == nil {
		t.Fatal("中断时应当返回错误")
	}
	if f.store.State() != nil {
		t.Fatal("中断时不应保存不完整的排行榜")
	}
	done := len(f.store.Progress())
	if done < 6 {
		t.Fatalf("应当保存已完成的进度，实际为 %d", done)
	}
	host.hook = nil
	calls := host.calls
	f.run(t)
	if host.calls-calls != 12-done {
		t.Errorf("已上传 %d 张，恢复后应当只上传剩余的，实际又上传了 %d 张", done, host.calls-calls)
	}
	if len(f.store.Progress()) != 0 {
		t.Error("完成后应当清除进度")
	}
}

func TestRemovesRetiredImagesFromHost(t *testing.T) {
	host := &fakeHost{name: "s3"}
	f := setup(t, host)
	first := f.run(t)
	gone := first.Items[0].Image
	day := func(n int, ids ...int64) *store.State {
		f.now = func() time.Time { return time.Date(2026, 12, 25+n, 14, 0, 0, 0, pixiv.JST) }
		f.src.date, f.src.ids = f.now().AddDate(0, 0, -1).Format(time.DateOnly), ids
		return f.run(t)
	}

	// 作品 1、2 下榜：保留期内不删除
	if s := day(1, 3, 4, 5, 6, 7); len(host.removed) != 0 || len(s.Retired) != 2 {
		t.Fatalf("刚下榜的图片不应立即删除: %v %+v", host.removed, s.Retired)
	}
	// 作品 2 重新上榜，只删除作品 1；删除失败时下次再试
	host.removeErr = errors.New("超时")
	if s := day(3, 2, 3, 4, 5, 6); len(host.removed) != 1 || host.removed[0] != gone.Value || len(s.Retired) != 2 { // 作品 1（待重试）和 7
		t.Fatalf("应当只尝试删除作品 1: %v %+v", host.removed, s.Retired)
	}
	host.removeErr, host.removed = nil, nil
	if s := day(5, 2, 3, 4, 5, 6); len(host.removed) != 2 || len(s.Retired) != 0 {
		t.Errorf("应当删除作品 1 和 7: %v %+v", host.removed, s.Retired)
	}

	// 关闭清理时不删除任何图片
	f.cfg.ClearOverdue, host.removed = false, nil
	if s := day(7, 8, 9, 10, 11, 12); len(host.removed) != 0 || len(s.Retired) != 0 {
		t.Errorf("CLEAR_OVERDUE 为 false 时不应删除: %v", host.removed)
	}
}

func TestLockedByAnotherProcess(t *testing.T) {
	f := setup(t)
	other, _ := store.Open(f.dir)
	unlock, err := other.Lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := f.Run(context.Background()); !errors.Is(err, store.ErrLocked) || f.src.rankings != 0 {
		t.Errorf("另一个进程刷新时应当跳过，实际为 %v", err)
	}
}

func TestPanicIsRecovered(t *testing.T) {
	f := setup(t)
	f.src.image = func(string) ([]byte, error) { panic("boom") }
	if err := f.Run(context.Background()); err == nil {
		t.Error("panic 应当转为错误")
	}
	f.src.image = nil
	f.run(t) // 锁已释放，可以继续工作
}

func TestLoopRecoversFromFailure(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.Loop(ctx); close(done) }()
	for deadline := time.Now().Add(5 * time.Second); f.store.State() == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("启动后应当立即刷新")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("ctx 结束后应当退出")
	}
}

func TestBackoff(t *testing.T) {
	for n, want := range map[int]time.Duration{1: time.Minute, 2: 2 * time.Minute, 5: 16 * time.Minute, 7: time.Hour, 100: time.Hour} {
		if got := backoff(n); got < want*8/10 || got > want*12/10 {
			t.Errorf("backoff(%d) = %s，应当在 %s 左右", n, got, want)
		}
	}
}

func TestProcessImage(t *testing.T) {
	big, small := testJPEG(100), testJPEG(30)
	if out, err := processImage(big, true); err != nil || len(out) >= len(big) {
		t.Errorf("应当变小: %d -> %d, %v", len(big), len(out), err)
	}
	if out, err := processImage(big, false); err != nil || !bytes.Equal(out, big) {
		t.Errorf("关闭压缩时应当保持原样: %v", err)
	}
	if out, err := processImage(small, true); err != nil || !bytes.Equal(out, small) {
		t.Errorf("压缩后反而变大时应当保留原图: %v", err)
	}
	for name, data := range map[string][]byte{"空": nil, "网页": []byte("<html>"), "截断": big[:len(big)/2]} {
		if _, err := processImage(data, false); err == nil {
			t.Errorf("%s 应当被识别为无效图片", name)
		}
	}
}

func TestImageName(t *testing.T) {
	a := imageName("https://i.pximg.net/img/2026/12/22/00/00/26/1_p0_master1200.jpg")
	b := imageName("https://i.pximg.net/img/2026/12/23/00/00/00/1_p0_master1200.jpg")
	if a == b || !strings.HasPrefix(a, "1_p0_master1200-") || !strings.HasSuffix(a, ".jpg") {
		t.Errorf("更换图片后文件名应当不同: %s, %s", a, b)
	}
	st, _ := store.Open(t.TempDir())
	for _, u := range []string{"https://i.pximg.net/", "https://i.pximg.net/..", "https://i.pximg.net/a%2f..%2fb.jpg", "https://i.pximg.net/é.PNG", ":"} {
		if name := imageName(u); st.SaveImage(name, []byte("x")) != nil {
			t.Errorf("%s 生成了不合法的文件名 %q", u, name)
		}
	}
}
