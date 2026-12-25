package web

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestLegacyAPI(t *testing.T) {
	c := cfg()
	c.URL = "https://a.example/"
	h := Handler(c, newStore(t, true))

	// 字段、类型均与 6.x 的实际返回值一致
	want := `{"data":[` +
		`{"id":1,"url":"https://a.example/images/1-ab.jpg","title":"\"\u003e\u003cscript\u003ealert(1)\u003c/script\u003e","tags":[],"width":1200,"height":1600,"page_count":"0","rank":7,"yesterday_rank":0,"user_id":0,"user_name":"\u003cb\u003e","uploaded_at":0},` +
		`{"id":2,"url":"https://cdn.example/2.jpg","title":"","tags":[],"width":0,"height":0,"page_count":"0","rank":0,"yesterday_rank":0,"user_id":0,"user_name":"","uploaded_at":0},` +
		`{"id":3,"url":"https://i.pixiv.re/3.jpg","title":"","tags":[],"width":0,"height":0,"page_count":"0","rank":0,"yesterday_rank":0,"user_id":0,"user_name":"","uploaded_at":0}],` +
		`"image":["https://a.example/images/1-ab.jpg","https://cdn.example/2.jpg","https://i.pixiv.re/3.jpg"],` +
		`"url":["artworks/1","artworks/2","artworks/3"],"date":"2026-12-24"}`
	for _, target := range []string{"/?r=api/pixiv-json", "/?r=api%2Fpixiv-json", "/index.php?r=api/pixiv-json", "/?r=api/pixivJson", "/?r=api/pixiv-json&limit=1"} {
		w := get(h, target)
		if got := strings.TrimSpace(w.Body.String()); w.Code != 200 || got != want {
			t.Errorf("%s 返回值不兼容:\n得到 %s\n应为 %s", target, got, want)
		}
		if w.Header().Get("Access-Control-Allow-Origin") != "*" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Errorf("%s 响应头异常: %v", target, w.Header())
		}
	}

	var source legacyRanking
	if err := json.Unmarshal(get(h, "/?r=api/source-json").Body.Bytes(), &source); err != nil {
		t.Fatal(err)
	}
	if source.Data[0].URL != "https://i.pximg.net/1.jpg" || source.Image[1] != "https://i.pximg.net/2.jpg" || source.URL[2] != "artworks/3" {
		t.Errorf("source-json 应当返回 Pixiv 原始地址: %+v", source)
	}

	if w := get(Handler(c, newStore(t, false)), "/?r=api/pixiv-json"); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("没有数据时应当返回空数组: %d %s", w.Code, w.Body)
	}
}

func TestLegacyRoutes(t *testing.T) {
	h := Handler(cfg(), newStore(t, true))
	for target, code := range map[string]int{"/index.php?limit=1": 200, "/?r=index": 200, "/?r=": 200, "/?r=api/none": 404, "/?r=../x": 404} {
		w := get(h, target)
		if w.Code != code || (code == 200 && !strings.Contains(w.Body.String(), `<main class="widget">`)) {
			t.Errorf("%s 应当返回 %d，实际为 %d", target, code, w.Code)
		}
	}
}
