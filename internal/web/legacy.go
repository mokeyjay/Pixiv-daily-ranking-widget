package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/store"
)

// 6.x 及之前的版本通过 ?r=api/pixiv-json 形式的参数路由。
// 仍有第三方在调用这些接口，因此路径、字段和类型都必须与旧版保持一致。

type legacyItem struct {
	ID            int64    `json:"id"`
	URL           string   `json:"url"`
	Title         string   `json:"title"`
	Tags          []string `json:"tags"`
	Width         int      `json:"width"`
	Height        int      `json:"height"`
	PageCount     string   `json:"page_count"` // 旧版直接透传 Pixiv 的返回值，是字符串
	Rank          int      `json:"rank"`
	YesterdayRank int      `json:"yesterday_rank"`
	UserID        int64    `json:"user_id"`
	UserName      string   `json:"user_name"`
	UploadedAt    int64    `json:"uploaded_at"`
}

type legacyRanking struct {
	Data  []legacyItem `json:"data"`
	Image []string     `json:"image"`
	URL   []string     `json:"url"`
	Date  string       `json:"date"`
}

// root 处理首页及旧版的参数路由。
func (s *server) root(w http.ResponseWriter, r *http.Request) {
	// 旧版会把 pixiv-json、pixiv_json、pixivJson 视为同一个名称
	route := strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(r.URL.Query().Get("r")))
	switch route {
	case "", "index", "index/index":
		s.widget(w, r)
	case "api/pixivjson":
		base := s.publicURL(r)
		s.legacyAPI(w, func(item store.Item) string { return imageURL(base, item) })
	case "api/sourcejson":
		s.legacyAPI(w, func(item store.Item) string { return item.SourceURL })
	default:
		http.NotFound(w, r)
	}
}

func (s *server) legacyAPI(w http.ResponseWriter, itemURL func(store.Item) string) {
	w.Header().Set("Access-Control-Allow-Origin", "*")

	state := s.store.State()
	if state == nil {
		// 旧版在数据尚未就绪时返回空数组
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, []any{})
		return
	}

	// 旧版接口不支持 limit 参数，始终返回全部数据
	result := legacyRanking{Date: state.Date}
	for _, item := range state.Items[:min(s.cfg.Limit, len(state.Items))] {
		tags := item.Tags
		if tags == nil {
			tags = []string{}
		}
		link := itemURL(item)
		result.Data = append(result.Data, legacyItem{
			ID: item.ID, URL: link, Title: item.Title, Tags: tags, Width: item.Width, Height: item.Height,
			PageCount: strconv.Itoa(item.PageCount), Rank: item.Rank, YesterdayRank: item.YesterdayRank,
			UserID: item.UserID, UserName: item.UserName, UploadedAt: item.UploadedAt,
		})
		result.Image = append(result.Image, link)
		result.URL = append(result.URL, "artworks/"+strconv.FormatInt(item.ID, 10))
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, result)
}
