package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/config"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/pixiv"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/store"
)

func newStore(t *testing.T, withData bool) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if withData {
		st.SaveImage("1-ab.jpg", []byte("jpeg"))
		if err := st.SaveState(&store.State{Date: "2026-12-24", UpdatedAt: time.Now(), Items: []store.Item{
			{Artwork: pixiv.Artwork{ID: 1, Rank: 7, Width: 1200, Height: 1600, Title: `"><script>alert(1)</script>`, UserName: "<b>", SourceURL: "https://i.pximg.net/1.jpg"}, Image: store.Ref{Host: "local", Value: "1-ab.jpg"}},
			{Artwork: pixiv.Artwork{ID: 2, SourceURL: "https://i.pximg.net/2.jpg"}, Image: store.Ref{Host: "s3", Value: "https://cdn.example/2.jpg"}},
			{Artwork: pixiv.Artwork{ID: 3, SourceURL: "https://i.pximg.net/3.jpg"}},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func cfg() *config.Config {
	return &config.Config{Limit: 50, Service: true, BackgroundColor: "transparent"}
}

func get(h http.Handler, target string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", target, nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestWidget(t *testing.T) {
	h := Handler(cfg(), newStore(t, true))
	w := get(h, "/")
	body := w.Body.String()
	if w.Code != 200 || strings.Count(body, `<li class="slide"`) != 3 {
		t.Fatalf("页面异常: %d\n%s", w.Code, body)
	}
	if strings.Contains(body, "<script>alert(1)") || strings.Contains(body, "<b>") {
		t.Error("作品标题和作者名必须转义")
	}
	for _, want := range []string{`src="images/1-ab.jpg"`, `data-src="https://cdn.example/2.jpg"`, `data-src="https://i.pixiv.re/3.jpg"`,
		`width="1200" height="1600"`, `<span class="rank">7</span>`,
		"https://www.pixiv.net/artworks/2", "Top50", "background-color: transparent;"} {
		if !strings.Contains(body, want) {
			t.Errorf("页面缺少 %s", want)
		}
	}
	// 内联脚本必须与 CSP 中的摘要完全一致，否则浏览器会拒绝执行
	script := between(t, body, "<script>", "</script>")
	style := between(t, body, "<style>", "</style>")
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, cspHash(script)) || !strings.Contains(csp, cspHash(style)) {
		t.Errorf("CSP 摘要与内容不一致: %s", csp)
	}
}

func between(t *testing.T, s, start, end string) string {
	t.Helper()
	_, s, ok := strings.Cut(s, start)
	s, _, ok2 := strings.Cut(s, end)
	if !ok || !ok2 {
		t.Fatalf("找不到 %s", start)
	}
	return s
}

func TestOptions(t *testing.T) {
	st := newStore(t, true)
	h := Handler(cfg(), st)
	count := func(h http.Handler, target string) int {
		return strings.Count(get(h, target).Body.String(), `<li class="slide"`)
	}
	for target, want := range map[string]int{"/?limit=1": 1, "/?limit=999": 3, "/?limit=0": 3, "/?limit=-1": 3, "/?limit=x": 3} {
		if got := count(h, target); got != want {
			t.Errorf("%s 应当有 %d 项，实际 %d 项", target, want, got)
		}
	}
	for query, want := range map[string]string{
		"f00": "#f00", "%23FF0000": "#FF0000", "ff000080": "#ff000080",
		"fff%3B%7D%3C/style%3E": "transparent", "red": "transparent", "12345": "transparent",
	} {
		if body := get(h, "/?color="+query).Body.String(); !strings.Contains(body, "background-color: "+want+";") {
			t.Errorf("color=%s 的背景色应为 %s", query, want)
		}
	}
	c := cfg()
	c.Service = false
	h = Handler(c, st)
	if count(h, "/?limit=1") != 3 || strings.Contains(get(h, "/?color=f00").Body.String(), "#f00") {
		t.Error("SERVICE 为 false 时应当忽略 url 参数")
	}
}

func TestLoadingAndHeaderScript(t *testing.T) {
	c := cfg()
	c.HeaderScript = `var a = "<b>" && 1 < 2;`
	w := get(Handler(c, newStore(t, false)), "/")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "排行榜更新中") || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("没有数据时应当显示加载页: %d %v", w.Code, w.Header())
	}
	w = get(Handler(c, newStore(t, true)), "/")
	if !strings.Contains(w.Body.String(), "<script>"+c.HeaderScript+"</script>") || !strings.Contains(w.Header().Get("Content-Security-Policy"), cspHash(c.HeaderScript)) {
		t.Error("HEADER_SCRIPT 应当原样输出并被 CSP 放行")
	}
}

func TestAPI(t *testing.T) {
	type result struct {
		Date string
		Data []struct {
			ID         int64
			URL        string `json:"url"`
			SourceURL  string `json:"source_url"`
			ArtworkURL string `json:"artwork_url"`
			Tags       []string
		}
	}
	call := func(h http.Handler, target string, header ...string) (r result) {
		w := get(h, target, header...)
		if w.Code != 200 || w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("接口异常: %d %v", w.Code, w.Header())
		}
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	st := newStore(t, true)
	r := call(Handler(cfg(), st), "http://a.example/api/ranking", "X-Forwarded-Proto", "https")
	if r.Date != "2026-12-24" || len(r.Data) != 3 || r.Data[0].URL != "https://a.example/images/1-ab.jpg" ||
		r.Data[1].URL != "https://cdn.example/2.jpg" || r.Data[2].URL != "https://i.pixiv.re/3.jpg" ||
		r.Data[0].SourceURL != "https://i.pximg.net/1.jpg" || r.Data[0].Tags == nil || r.Data[0].ArtworkURL != "https://www.pixiv.net/artworks/1" {
		t.Errorf("接口数据不符合预期: %+v", r)
	}
	c := cfg()
	c.URL = "https://b.example/pixiv/"
	h := Handler(c, st)
	// 无论反向代理是否去掉路径前缀都应当可用
	for _, target := range []string{"/api/ranking?limit=1", "/pixiv/api/ranking?limit=1"} {
		if r = call(h, target); len(r.Data) != 1 || r.Data[0].URL != "https://b.example/pixiv/images/1-ab.jpg" {
			t.Errorf("%s: %+v", target, r)
		}
	}
	if w := get(Handler(cfg(), newStore(t, false)), "/api/ranking"); w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Errorf("没有数据时应当返回 503，实际为 %d", w.Code)
	}
}

func TestImages(t *testing.T) {
	h := Handler(cfg(), newStore(t, true))
	w := get(h, "/images/1-ab.jpg")
	if w.Code != 200 || w.Body.String() != "jpeg" || w.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("图片响应异常: %d %v", w.Code, w.Header())
	}
	for _, target := range []string{"/images/", "/images/none.jpg", "/images/..%2franking.json", "/images/%2e%2e/ranking.json", "/ranking.json", "/images/.tmp-1"} {
		if w := get(h, target); w.Code == http.StatusOK {
			t.Errorf("%s 不应可访问: %s", target, w.Body)
		}
	}
}

func TestMisc(t *testing.T) {
	h := Handler(cfg(), newStore(t, false))
	if w := get(h, "/healthz"); w.Code != 200 || !strings.Contains(w.Body.String(), "loading") {
		t.Errorf("健康检查异常: %d %s", w.Code, w.Body)
	}
	if w := get(h, "/demo.html"); w.Code != 200 || !strings.Contains(w.Body.String(), "iframe") {
		t.Errorf("演示页异常: %d", w.Code)
	}
	r := httptest.NewRequest("POST", "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST 应当返回 405，实际为 %d", w.Code)
	}
}
