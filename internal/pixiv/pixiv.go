// Package pixiv 负责读取 Pixiv 每日排行榜、下载缩略图。
package pixiv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL = "https://www.pixiv.net"
	referer        = "https://www.pixiv.net/ranking.php?mode=daily"
	userAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

	maxRankingBytes = 5 << 20
	maxImageBytes   = 20 << 20
	maxPages        = 10
)

// JST 是 Pixiv 排行榜日期所用的时区。
var JST = time.FixedZone("JST", 9*60*60)

// Artwork 是排行榜中的一个作品。
type Artwork struct {
	ID            int64    `json:"id"`
	Title         string   `json:"title"`
	SourceURL     string   `json:"source_url"`
	Tags          []string `json:"tags"`
	Width         int      `json:"width"`
	Height        int      `json:"height"`
	PageCount     int      `json:"page_count"`
	Rank          int      `json:"rank"`
	YesterdayRank int      `json:"yesterday_rank"`
	UserID        int64    `json:"user_id"`
	UserName      string   `json:"user_name"`
	UploadedAt    int64    `json:"uploaded_at"`
}

// Ranking 是某一天的排行榜。Date 的格式为 2006-01-02。
type Ranking struct {
	Date     string
	Artworks []Artwork
}

// StatusError 表示服务器返回了非 200 状态码。
type StatusError struct{ Code int }

func (e *StatusError) Error() string { return fmt.Sprintf("HTTP 状态码 %d", e.Code) }

// Client 是 Pixiv 客户端。
type Client struct {
	http      *http.Client
	baseURL   string
	allowHost func(host string) bool
}

// New 创建客户端。proxy 为 nil 时沿用 HTTP_PROXY 等标准环境变量。
func New(proxy *url.URL) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy != nil {
		transport.Proxy = http.ProxyURL(proxy)
	}
	c := &Client{baseURL: defaultBaseURL, allowHost: isPixivHost}
	c.http = &http.Client{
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

func isPixivHost(host string) bool {
	return host == "www.pixiv.net" || isImageHost(host)
}

func isImageHost(host string) bool {
	return host == "pximg.net" || strings.HasSuffix(host, ".pximg.net")
}

// LatestDate 返回当前最新一期排行榜的日期。
func (c *Client) LatestDate(ctx context.Context, rankingType string) (string, error) {
	p, err := c.page(ctx, rankingType, 1)
	if err != nil {
		return "", err
	}
	return p.date, nil
}

// Ranking 读取排行榜前 limit 名。无法查看的作品会被跳过，但不会用 limit 名以后的作品补位，
// 因此数量可能略少于 limit。
func (c *Client) Ranking(ctx context.Context, rankingType string, limit int) (*Ranking, error) {
	ranking := &Ranking{}
	seen := map[int64]bool{}

	done := false
	for n := 1; n <= maxPages && !done; n++ {
		p, err := c.page(ctx, rankingType, n)
		if err != nil {
			return nil, err
		}
		if ranking.Date == "" {
			ranking.Date = p.date
		} else if ranking.Date != p.date {
			// 翻页途中排行榜刚好更新，混用两天的数据会导致排名错乱。
			return nil, fmt.Errorf("读取期间排行榜由 %s 更新为 %s", ranking.Date, p.date)
		}
		for _, a := range p.artworks {
			if seen[a.ID] {
				continue
			}
			// 前 limit 名全都无法查看时，至少保留一个作品
			if len(ranking.Artworks) > 0 && a.Rank > limit {
				done = true
				break
			}
			seen[a.ID] = true
			ranking.Artworks = append(ranking.Artworks, a)
			if a.Rank >= limit || len(ranking.Artworks) >= limit {
				done = true
				break
			}
		}
		if !p.hasNext {
			break
		}
	}

	if len(ranking.Artworks) == 0 {
		return nil, errors.New("排行榜中没有可用的作品")
	}
	return ranking, nil
}

type page struct {
	date     string
	artworks []Artwork
	hasNext  bool
}

func (c *Client) page(ctx context.Context, rankingType string, n int) (*page, error) {
	query := url.Values{"mode": {"daily"}, "format": {"json"}, "p": {strconv.Itoa(n)}}
	if rankingType != "" {
		query.Set("content", rankingType)
	}

	body, err := c.get(ctx, c.baseURL+"/ranking.php?"+query.Encode(), maxRankingBytes)
	if err != nil {
		return nil, fmt.Errorf("读取排行榜第 %d 页: %w", n, err)
	}
	p, err := c.parsePage(body)
	if err != nil {
		return nil, fmt.Errorf("解析排行榜第 %d 页: %w", n, err)
	}
	return p, nil
}

func (c *Client) parsePage(body []byte) (*page, error) {
	var raw struct {
		Error    string          `json:"error"`
		Date     string          `json:"date"`
		Next     json.RawMessage `json:"next"` // 有下一页时是页码，否则为 false
		Contents []struct {
			ID         flexInt  `json:"illust_id"`
			Title      string   `json:"title"`
			URL        string   `json:"url"`
			Tags       []string `json:"tags"`
			Width      flexInt  `json:"width"`
			Height     flexInt  `json:"height"`
			PageCount  flexInt  `json:"illust_page_count"`
			Rank       flexInt  `json:"rank"`
			YesRank    flexInt  `json:"yes_rank"`
			UserID     flexInt  `json:"user_id"`
			UserName   string   `json:"user_name"`
			UploadedAt flexInt  `json:"illust_upload_timestamp"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	if raw.Error != "" {
		return nil, fmt.Errorf("pixiv 返回错误: %s", raw.Error)
	}
	date, err := time.Parse("20060102", raw.Date)
	if err != nil {
		return nil, fmt.Errorf("排行榜日期异常: %q", raw.Date)
	}

	next := string(raw.Next)
	p := &page{
		date:    date.Format(time.DateOnly),
		hasNext: next != "" && next != "false" && next != "null",
	}
	for _, item := range raw.Contents {
		// 个别作品数据异常时跳过它，而不是让整个排行榜失败。
		// 已被删除或设为不可见的作品，图片会是 /common/images/ 下的占位图。
		if item.ID <= 0 || c.checkImageURL(item.URL) != nil || strings.Contains(item.URL, "/common/images/") {
			continue
		}
		p.artworks = append(p.artworks, Artwork{
			ID:            int64(item.ID),
			Title:         item.Title,
			SourceURL:     item.URL,
			Tags:          item.Tags,
			Width:         int(item.Width),
			Height:        int(item.Height),
			PageCount:     int(item.PageCount),
			Rank:          int(item.Rank),
			YesterdayRank: int(item.YesRank),
			UserID:        int64(item.UserID),
			UserName:      item.UserName,
			UploadedAt:    int64(item.UploadedAt),
		})
	}
	return p, nil
}

// Download 下载一张缩略图。
func (c *Client) Download(ctx context.Context, imageURL string) ([]byte, error) {
	if err := c.checkImageURL(imageURL); err != nil {
		return nil, err
	}
	return c.get(ctx, imageURL, maxImageBytes)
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

func (c *Client) get(ctx context.Context, target string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", referer)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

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

// ProxyURL 返回第三方反向代理的图片地址，可绕过 Pixiv 防盗链直接展示。
// 仅作为自有图床不可用时的保底。
func ProxyURL(sourceURL string) string {
	return strings.Replace(sourceURL, "://i.pximg.net/", "://i.pixiv.re/", 1)
}

// flexInt 兼容 Pixiv 接口中时而为数字、时而为字符串的整数。
type flexInt int64

func (n *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" || s == "false" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return fmt.Errorf("不是整数: %s", b)
	}
	*n = flexInt(v)
	return nil
}
