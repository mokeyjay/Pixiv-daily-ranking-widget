// Package web 提供小挂件页面、API 和本地图片。
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/config"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/pixiv"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/store"
)

//go:embed assets
var assets embed.FS

var (
	widgetTemplate  = template.Must(template.ParseFS(assets, "assets/widget.html"))
	loadingTemplate = template.Must(template.ParseFS(assets, "assets/loading.html"))
	demoHTML        = mustRead("assets/demo.html")
	widgetCSS       = mustRead("assets/widget.css")
	widgetJS        = mustRead("assets/widget.js")
	loadingCSS      = mustRead("assets/loading.css")
	loadingJS       = mustRead("assets/loading.js")

	hexColorPattern = regexp.MustCompile(`^([0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	hostPattern     = regexp.MustCompile(`^[0-9A-Za-z.\-]+(:[0-9]+)?$|^\[[0-9A-Fa-f:.]+\](:[0-9]+)?$`)
)

func mustRead(name string) string {
	b, err := assets.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

type server struct {
	cfg   *config.Config
	store *store.Store
}

// Handler 返回完整的 HTTP 处理器。
func Handler(cfg *config.Config, st *store.Store) http.Handler {
	s := &server{cfg: cfg, store: st}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.root)
	mux.HandleFunc("GET /index.php", s.root) // 兼容 6.x 及之前的版本
	mux.HandleFunc("GET /demo.html", s.demo)
	mux.HandleFunc("GET /api/ranking", s.ranking)
	mux.HandleFunc("GET /images/{name}", s.image)
	mux.HandleFunc("GET /healthz", s.health)

	return stripBasePath(cfg.URL, securityHeaders(mux))
}

// stripBasePath 让程序部署在子路径下时，无论反向代理是否去掉了路径前缀都能正常工作。
func stripBasePath(base string, next http.Handler) http.Handler {
	u, err := url.Parse(base)
	if err != nil || u.Path == "" || u.Path == "/" {
		return next
	}
	stripped := http.StripPrefix(strings.TrimSuffix(u.Path, "/"), next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, u.Path) {
			stripped.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 挂件本来就是给别人用 iframe 嵌入的，因此不设置 X-Frame-Options。
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// options 返回本次请求使用的背景色和数量。
func (s *server) options(r *http.Request) (color string, limit int) {
	color, limit = s.cfg.BackgroundColor, s.cfg.Limit
	if !s.cfg.Service {
		return color, limit
	}
	query := r.URL.Query()
	if v := strings.TrimPrefix(query.Get("color"), "#"); hexColorPattern.MatchString(v) {
		color = "#" + v
	}
	if n, err := strconv.Atoi(query.Get("limit")); err == nil && n > 0 {
		limit = min(n, limit)
	}
	return color, limit
}

type slide struct {
	Rank     int
	Title    string
	Author   string
	Link     string
	Image    string
	Fallback string
	Width    int
	Height   int
	First    bool
}

func (s *server) widget(w http.ResponseWriter, r *http.Request) {
	color, limit := s.options(r)
	state := s.store.State()

	page := struct {
		Count        int
		CSS          template.CSS
		JS           template.JS
		HeaderScript template.JS
		Slides       []slide
	}{Count: limit, HeaderScript: template.JS(s.cfg.HeaderScript)}

	// color 来自已校验的配置或 url 参数，不会包含能逃逸出声明的字符。
	background := fmt.Sprintf("html, body { background-color: %s; }\n", color)

	if state == nil {
		page.CSS, page.JS = template.CSS(background+loadingCSS), template.JS(loadingJS)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", policy(string(page.CSS), string(page.JS)))
		render(w, loadingTemplate, page)
		return
	}

	page.CSS, page.JS = template.CSS(background+widgetCSS), template.JS(widgetJS)
	items := state.Items[:min(limit, len(state.Items))]
	page.Count = len(items)
	for i, item := range items {
		page.Slides = append(page.Slides, slide{
			Rank:     item.Rank,
			Title:    item.Title,
			Author:   item.UserName,
			Link:     artworkURL(item.ID),
			Image:    imageURL(s.cfg.URL, item),
			Fallback: pixiv.ProxyURL(item.SourceURL),
			Width:    item.Width,
			Height:   item.Height,
			First:    i == 0,
		})
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("Content-Security-Policy", policy(string(page.CSS), string(page.JS), s.cfg.HeaderScript))
	render(w, widgetTemplate, page)
}

func render(w http.ResponseWriter, tpl *template.Template, data any) {
	var buf strings.Builder
	if err := tpl.Execute(&buf, data); err != nil {
		slog.Error("渲染页面失败", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(buf.String()))
}

// policy 生成内容安全策略：只允许执行内容完全一致的内联脚本。
// strict-dynamic 使 HEADER_SCRIPT 中的统计代码可以继续加载它自己的脚本。
func policy(css string, scripts ...string) string {
	var hashes []string
	for _, script := range scripts {
		if script != "" {
			hashes = append(hashes, cspHash(script))
		}
	}
	return "default-src 'none'; img-src * data:; connect-src *; base-uri 'none'; form-action 'none'; " +
		"style-src " + cspHash(css) + "; script-src 'strict-dynamic' " + strings.Join(hashes, " ")
}

func cspHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

func (s *server) demo(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(demoHTML))
}

type apiItem struct {
	pixiv.Artwork
	URL        string `json:"url"`
	ArtworkURL string `json:"artwork_url"`
}

func (s *server) ranking(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")

	state := s.store.State()
	if state == nil {
		w.Header().Set("Retry-After", "30")
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "排行榜尚未就绪，请稍后再试"})
		return
	}

	_, limit := s.options(r)
	items := state.Items[:min(limit, len(state.Items))]
	base := s.publicURL(r)
	data := make([]apiItem, 0, len(items))
	for _, item := range items {
		if item.Tags == nil {
			item.Tags = []string{}
		}
		data = append(data, apiItem{Artwork: item.Artwork, URL: imageURL(base, item), ArtworkURL: artworkURL(item.ID)})
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, struct {
		Date      string    `json:"date"`
		Type      string    `json:"type"`
		UpdatedAt time.Time `json:"updated_at"`
		Data      []apiItem `json:"data"`
	}{state.Date, state.Type, state.UpdatedAt, data})
}

func (s *server) image(w http.ResponseWriter, r *http.Request) {
	path, ok := s.store.ImagePath(r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	// 文件名包含原图地址的摘要，内容不会改变，可以永久缓存。
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

// health 只反映进程是否存活。排行榜拿不到时重启也无济于事，因此仅体现在内容里。
func (s *server) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	state := s.store.State()
	if state == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "loading"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "date": state.Date, "count": len(state.Items), "updated_at": state.UpdatedAt,
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// publicURL 返回以 / 结尾的对外访问地址。API 的调用者在别的网站上，因此必须是绝对地址。
func (s *server) publicURL(r *http.Request) string {
	if s.cfg.URL != "" || !hostPattern.MatchString(r.Host) {
		return s.cfg.URL
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/"
}

// imageURL 返回图片地址。base 为空时，本地图片使用相对地址。
func imageURL(base string, item store.Item) string {
	switch item.Image.Host {
	case "":
		return pixiv.ProxyURL(item.SourceURL)
	case config.HostLocal:
		return base + "images/" + item.Image.Value
	default:
		return item.Image.Value
	}
}

func artworkURL(id int64) string {
	return "https://www.pixiv.net/artworks/" + strconv.FormatInt(id, 10)
}
