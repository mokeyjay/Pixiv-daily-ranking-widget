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
	HostS3    = "s3"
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
	Session         string        // Pixiv 登录会话，用于获取仅限登录用户查看的作品
	Compress        bool          // 是否压缩缩略图
	ClearOverdue    bool          // 是否清理过期图片
	ImageHosting    []string      // 按优先级排列的图床
	S3              S3            // 对象存储图床
	HeaderScript    string        // 插入页面 <head> 的 js
	LogLevel        slog.Level    // 日志级别
}

// S3 是兼容 S3 协议的对象存储的配置。
type S3 struct {
	Endpoint  *url.URL // 接口地址
	Region    string   // 区域，留空时自动获取
	Bucket    string
	AccessKey string
	SecretKey string
	PublicURL string // 图片的公开访问地址，以 / 结尾
	Prefix    string // 对象名前缀，非空时以 / 结尾
	Style     string // 寻址方式：auto、path、virtual
}

var (
	// 背景色会原样写入 CSS，因此只放行颜色值会用到的字符。
	colorPattern = regexp.MustCompile(`^[#a-zA-Z0-9(),.%/ -]{1,100}$`)

	// 登录后的 PHPSESSID 由用户 ID 和随机字符组成，访客的则没有用户 ID。
	sessionPattern = regexp.MustCompile(`^[0-9]+_[0-9A-Za-z_-]+$`)

	s3PrefixPattern = regexp.MustCompile(`^[0-9A-Za-z_-]+(/[0-9A-Za-z_-]+)*$`)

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
		Session:         l.str("PIXIV_PHPSESSID", ""),
		Compress:        l.boolean("COMPRESS", true),
		ClearOverdue:    l.boolean("CLEAR_OVERDUE", true),
		ImageHosting:    l.list("IMAGE_HOSTING", []string{HostLocal}),
		HeaderScript:    l.str("HEADER_SCRIPT", ""),
		LogLevel:        l.logLevel("LOG_LEVEL"),
	}

	if !colorPattern.MatchString(c.BackgroundColor) {
		l.fail("BACKGROUND_COLOR", "不是有效的颜色值")
	}
	if !slices.Contains([]string{"", "illust", "manga"}, c.RankingType) {
		l.fail("RANKING_TYPE", "必须为空、illust 或 manga")
	}
	if c.Session != "" && !sessionPattern.MatchString(c.Session) {
		// 不能输出它的值，以免泄露到日志中
		l.fail("PIXIV_PHPSESSID", "格式不正确。应当是登录 Pixiv 后名为 PHPSESSID 的 cookie 的值，形如 12345_abcdef")
	}
	if strings.Contains(strings.ToLower(c.HeaderScript), "</script") {
		l.fail("HEADER_SCRIPT", "只填写 js 内容，不要包含 <script> 标签")
	}
	for _, host := range c.ImageHosting {
		switch {
		case host == HostLocal:
		case host == HostS3:
			c.S3 = l.s3()
		case slices.Contains(removedHosts, host):
			l.fail("IMAGE_HOSTING", fmt.Sprintf("图床 %s 已失效并被移除，可用图床：local、s3", host))
		default:
			l.fail("IMAGE_HOSTING", fmt.Sprintf("未知图床 %q，可用图床：local、s3", host))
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

func (l *loader) s3() S3 {
	required := func(name string) string {
		v := l.str(name, "")
		if v == "" {
			l.fail(name, "启用 s3 图床时必填")
		}
		return v
	}
	c := S3{
		Region:    l.str("S3_REGION", ""),
		Bucket:    required("S3_BUCKET"),
		AccessKey: required("S3_ACCESS_KEY"),
		SecretKey: required("S3_SECRET_KEY"),
		Prefix:    strings.Trim(l.str("S3_PREFIX", "pixiv"), "/"),
		Style:     l.str("S3_ADDRESSING_STYLE", "auto"),
	}
	if required("S3_ENDPOINT") != "" {
		if endpoint := l.baseURL("S3_ENDPOINT"); endpoint != "" {
			c.Endpoint, _ = url.Parse(endpoint)
			if c.Endpoint.Path != "/" {
				l.fail("S3_ENDPOINT", "不能包含路径，bucket 请填写在 S3_BUCKET 中")
			}
		}
	}
	if required("S3_PUBLIC_URL") != "" {
		c.PublicURL = l.baseURL("S3_PUBLIC_URL")
	}
	if c.Prefix != "" {
		if !s3PrefixPattern.MatchString(c.Prefix) {
			l.fail("S3_PREFIX", "只能包含字母、数字、下划线、连字符和 /")
		}
		c.Prefix += "/"
	}
	if !slices.Contains([]string{"auto", "path", "virtual"}, c.Style) {
		l.fail("S3_ADDRESSING_STYLE", "必须为 auto、path 或 virtual")
	}
	return c
}

func (l *loader) logLevel(name string) slog.Level {
	var level slog.Level
	if err := level.UnmarshalText([]byte(l.str(name, "info"))); err != nil {
		l.fail(name, "必须为 debug、info、warn 或 error")
	}
	return level
}
