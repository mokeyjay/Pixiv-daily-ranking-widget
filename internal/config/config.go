// Package config 从环境变量读取并校验配置。
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MaxLimit 是 Pixiv 每日排行榜的作品总数，也是 LIMIT 的上限。
const MaxLimit = 500

// 支持的图床名称。
const (
	HostLocal = "local"
	HostSee   = "see"
)

// Config 是程序的全部配置。
type Config struct {
	Listen          string        // 监听地址
	DataDir         string        // 数据目录
	URL             string        // 对外访问地址，以 / 结尾；为空时根据请求自动推断
	BackgroundColor string        // 默认背景色
	Limit           int           // 展示和缓存的作品数量
	Service         bool          // 是否允许访客用 url 参数覆盖 color 和 limit
	RankingType     string        // 排行榜类型：空、illust、manga
	RefreshInterval time.Duration // 检查更新的间隔
	Proxy           *url.URL      // 访问 Pixiv 时使用的代理
	Compress        bool          // 是否压缩缩略图
	ClearOverdue    bool          // 是否清理过期图片
	ImageHosting    []string      // 按优先级排列的图床
	SeeToken        string        // S.EE 图床的 API token
	HeaderScript    string        // 插入页面 <head> 的 js
	LogLevel        slog.Level    // 日志级别
}

var (
	// 背景色会原样写入 CSS，因此只放行颜色值会用到的字符。
	colorPattern = regexp.MustCompile(`^[#a-zA-Z0-9(),.%/ -]{1,100}$`)

	// 旧版本支持、但已经失效的图床。单独列出以便给出明确的报错。
	removedHosts = []string{"58", "fifty-eight", "chkaja", "catbox", "tietuku", "riyugo", "smms"}
)

// Load 通过 getenv 读取配置。所有错误会一次性返回，避免用户逐个试错。
func Load(getenv func(string) string) (*Config, error) {
	l := &loader{getenv: getenv}

	c := &Config{
		Listen:          l.str("LISTEN", ":8080"),
		DataDir:         l.str("DATA_DIR", "data"),
		URL:             l.baseURL("URL"),
		BackgroundColor: l.str("BACKGROUND_COLOR", "transparent"),
		Limit:           l.integer("LIMIT", 50, 1, MaxLimit),
		Service:         l.boolean("SERVICE", true),
		RankingType:     l.str("RANKING_TYPE", ""),
		RefreshInterval: l.duration("REFRESH_INTERVAL", 30*time.Minute, time.Minute),
		Proxy:           l.proxy("PROXY"),
		Compress:        l.boolean("COMPRESS", true),
		ClearOverdue:    l.boolean("CLEAR_OVERDUE", true),
		ImageHosting:    l.list("IMAGE_HOSTING", []string{HostLocal}),
		SeeToken:        l.str("SEE_TOKEN", ""),
		HeaderScript:    l.str("HEADER_SCRIPT", ""),
		LogLevel:        l.logLevel("LOG_LEVEL"),
	}

	if !colorPattern.MatchString(c.BackgroundColor) {
		l.fail("BACKGROUND_COLOR", "不是有效的颜色值")
	}
	if !slices.Contains([]string{"", "illust", "manga"}, c.RankingType) {
		l.fail("RANKING_TYPE", "必须为空、illust 或 manga")
	}
	if strings.Contains(strings.ToLower(c.HeaderScript), "</script") {
		l.fail("HEADER_SCRIPT", "只填写 js 内容，不要包含 <script> 标签")
	}
	for _, host := range c.ImageHosting {
		switch {
		case host == HostLocal:
		case host == HostSee:
			if c.SeeToken == "" {
				l.fail("SEE_TOKEN", "启用 see 图床时必填")
			}
		case slices.Contains(removedHosts, host):
			l.fail("IMAGE_HOSTING", fmt.Sprintf("图床 %s 已失效并被移除，可用图床：local、see", host))
		default:
			l.fail("IMAGE_HOSTING", fmt.Sprintf("未知图床 %q，可用图床：local、see", host))
		}
	}

	return c, errors.Join(l.errs...)
}

type loader struct {
	getenv func(string) string
	errs   []error
}

func (l *loader) fail(name, msg string) {
	l.errs = append(l.errs, fmt.Errorf("配置项 %s %s", name, msg))
}

func (l *loader) str(name, def string) string {
	if v := strings.TrimSpace(l.getenv(name)); v != "" {
		return v
	}
	return def
}

func (l *loader) boolean(name string, def bool) bool {
	v := l.str(name, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(strings.ToLower(v))
	if err != nil {
		l.fail(name, "必须为 true 或 false")
	}
	return b
}

func (l *loader) integer(name string, def, minimum, maximum int) int {
	v := l.str(name, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < minimum || n > maximum {
		l.fail(name, fmt.Sprintf("必须为 %d 到 %d 之间的整数", minimum, maximum))
	}
	return n
}

func (l *loader) duration(name string, def, minimum time.Duration) time.Duration {
	v := l.str(name, "")
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < minimum {
		l.fail(name, fmt.Sprintf("必须为不小于 %s 的时长，例如 30m、1h", minimum))
	}
	return d
}

func (l *loader) list(name string, def []string) []string {
	var out []string
	for item := range strings.SplitSeq(l.str(name, ""), ",") {
		item = strings.ToLower(strings.TrimSpace(item))
		if item != "" && !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	if len(out) == 0 {
		return def
	}
	return out
}

func (l *loader) baseURL(name string) string {
	v := l.str(name, "")
	if v == "" {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		l.fail(name, "必须为完整的 http(s) 地址，例如 https://example.com/pixiv/")
		return ""
	}
	return strings.TrimRight(u.String(), "/") + "/"
}

func (l *loader) proxy(name string) *url.URL {
	v := l.str(name, "")
	if v == "" {
		return nil
	}
	if !strings.Contains(v, "://") {
		v = "http://" + v
	}
	// 代理地址可能含有密码，报错时不能带上原始内容。
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, u.Scheme) {
		l.fail(name, "格式错误，例如 127.0.0.1:1080 或 socks5://127.0.0.1:1080")
		return nil
	}
	return u
}

func (l *loader) logLevel(name string) slog.Level {
	var level slog.Level
	if err := level.UnmarshalText([]byte(l.str(name, "info"))); err != nil {
		l.fail(name, "必须为 debug、info、warn 或 error")
	}
	return level
}
