package pixiv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

const (
	defaultBaseURL = "https://www.pixiv.net"
	sessionCookie  = "PHPSESSID"

	maxRankingBytes = 5 << 20
	maxImageBytes   = 20 << 20
)

// 请求头与 Chrome 浏览 Pixiv 排行榜页面时实际发出的一致。升级时应当整组更新，避免互相矛盾。
var (
	browserHeaders = map[string]string{
		"User-Agent":         "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Safari/537.36",
		"Sec-Ch-Ua":          `"Google Chrome";v="159", "Not/A)Brand";v="8", "Chromium";v="159"`,
		"Sec-Ch-Ua-Mobile":   "?0",
		"Sec-Ch-Ua-Platform": `"Windows"`,
		"Accept-Language":    "zh-CN,zh;q=0.9",
	}
	// 页面向下滚动时，通过 fetch 加载后续排名
	rankingHeaders = map[string]string{
		"Accept":         "*/*",
		"Priority":       "u=1, i",
		"Sec-Fetch-Dest": "empty",
		"Sec-Fetch-Mode": "cors",
		"Sec-Fetch-Site": "same-origin",
	}
	// 页面中的 <img>
	imageHeaders = map[string]string{
		"Accept":         "image/jxl,image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8",
		"Priority":       "i",
		"Referer":        "https://www.pixiv.net/",
		"Sec-Fetch-Dest": "image",
		"Sec-Fetch-Mode": "no-cors",
		"Sec-Fetch-Site": "cross-site",
	}
)

// errSession 表示 Pixiv 不认可配置的登录会话。
var errSession = errors.New("登录会话已失效")

// StatusError 表示服务器返回了非 200 状态码。
type StatusError struct{ Code int }

func (e *StatusError) Error() string { return fmt.Sprintf("HTTP 状态码 %d", e.Code) }

// Client 是 Pixiv 客户端。
type Client struct {
	guest     *http.Client // 以访客身份访问 www.pixiv.net
	images    *http.Client // 下载图片，不携带任何 cookie
	transport http.RoundTripper
	session   string
	baseURL   string
	allowHost func(host string) bool
}

// New 创建客户端。proxy 为 nil 时沿用 HTTP_PROXY 等标准环境变量。
// session 是登录后的 PHPSESSID，仅用于获取排行榜，可以为空。
func New(proxy *url.URL, session string) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy != nil {
		transport.Proxy = http.ProxyURL(proxy)
	}
	c := &Client{transport: transport, session: session, baseURL: defaultBaseURL, allowHost: isPixivHost}
	c.guest = c.newSite()
	c.images = &http.Client{
		Transport: transport,
		Timeout:   60 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("重定向次数过多")
			}
			if !c.allowHost(req.URL.Host) {
				return fmt.Errorf("拒绝重定向到 %s", req.URL.Host)
			}
			return nil
		},
	}
	return c
}

// newSite 返回访问 www.pixiv.net 用的客户端。它像浏览器一样保留网站下发的 cookie。
// 排行榜接口正常时不会重定向，因此不跟随，这也避免了 cookie 被带到别处。
func (c *Client) newSite() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{
		Transport:     c.transport,
		Timeout:       60 * time.Second,
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// newMember 返回携带登录会话的客户端。每次都重新创建，不受上一次失效的影响。
func (c *Client) newMember() *http.Client {
	member := c.newSite()
	base, _ := url.Parse(c.baseURL)
	member.Jar.SetCookies(base, []*http.Cookie{{
		Name: sessionCookie, Value: c.session, Path: "/", Domain: cookieDomain(base), Secure: base.Scheme == "https", HttpOnly: true,
	}})
	return member
}

// cookieDomain 与 Pixiv 下发会话时一致，这样后续下发的同名 cookie 才会覆盖它，而不是并存。
func cookieDomain(base *url.URL) string {
	if base.Hostname() == "www.pixiv.net" {
		return "pixiv.net"
	}
	return ""
}

// SessionID 返回登录会话的摘要，用于判断会话是否更换过。没有会话时为空。
func SessionID(session string) string {
	if session == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("pixiv-session:" + session))
	return hex.EncodeToString(sum[:4])
}

func isPixivHost(host string) bool {
	return host == "www.pixiv.net" || isImageHost(host)
}

func isImageHost(host string) bool {
	return host == "pximg.net" || strings.HasSuffix(host, ".pximg.net")
}

// getRanking 请求排行榜接口的第 n 页。
func (c *Client) getRanking(ctx context.Context, site *http.Client, rankingType string, n int) ([]byte, error) {
	// 参数顺序与页面一致
	page := c.baseURL + "/ranking.php?mode=daily"
	if rankingType != "" {
		page += "&content=" + url.QueryEscape(rankingType)
	}
	req, err := newRequest(ctx, fmt.Sprintf("%s&format=json&p=%d", page, n), rankingHeaders)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", page)

	resp, err := site.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if site != c.guest && c.rejected(resp) {
		return nil, errSession
	}
	return readBody(resp, maxRankingBytes)
}

// rejected 判断登录会话是否不被认可。此时 Pixiv 会跳转到首页，或是换成一个新的访客会话。
func (c *Client) rejected(resp *http.Response) bool {
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusUnauthorized, http.StatusForbidden:
		return true
	}
	for _, cookie := range resp.Cookies() {
		if cookie.Name == sessionCookie && cookie.Value != c.session {
			return true
		}
	}
	return false
}

// Download 下载一张缩略图。
func (c *Client) Download(ctx context.Context, imageURL string) ([]byte, error) {
	if err := c.checkImageURL(imageURL); err != nil {
		return nil, err
	}
	req, err := newRequest(ctx, imageURL, imageHeaders)
	if err != nil {
		return nil, err
	}
	resp, err := c.images.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return readBody(resp, maxImageBytes)
}

func (c *Client) checkImageURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("图片地址无法解析")
	}
	if !c.allowHost(u.Host) || (u.Scheme != "https" && c.baseURL == defaultBaseURL) {
		return fmt.Errorf("图片地址不属于 Pixiv: %s", raw)
	}
	return nil
}

func newRequest(ctx context.Context, target string, headers map[string]string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	for _, group := range []map[string]string{browserHeaders, headers} {
		for name, value := range group {
			req.Header.Set(name, value)
		}
	}
	return req, nil
}

func readBody(resp *http.Response, maxBytes int64) ([]byte, error) {
	if resp.StatusCode != http.StatusOK {
		return nil, &StatusError{Code: resp.StatusCode}
	}
	// 响应体短于 Content-Length 时，ReadAll 会返回 io.ErrUnexpectedEOF。
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("响应超过 %d 字节", maxBytes)
	}
	return body, nil
}
