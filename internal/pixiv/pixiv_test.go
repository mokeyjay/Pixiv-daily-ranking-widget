package pixiv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(nil)
	c.baseURL = srv.URL
	c.allowHost = func(host string) bool { return isPixivHost(host) || host == strings.TrimPrefix(srv.URL, "http://") }
	return c
}

func contents(from, count int) string {
	var items []string
	for i := from; i < from+count; i++ {
		// 数字字段故意混用数字与字符串，与真实接口一致
		items = append(items, fmt.Sprintf(`{"illust_id":%d,"title":"t%d","url":"https://i.pximg.net/%d.jpg","tags":["a"],"width":1,"height":"2","illust_page_count":"3","rank":%d,"yes_rank":0,"user_id":9,"user_name":"u","illust_upload_timestamp":5}`, i, i, i, i))
	}
	return strings.Join(items, ",")
}

func TestRankingPaging(t *testing.T) {
	var pages []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		pages = append(pages, q.Get("p"))
		if q.Get("content") != "illust" || r.Header.Get("Referer") == "" {
			t.Errorf("请求参数不符合预期: %s", r.URL)
		}
		switch q.Get("p") {
		case "1":
			fmt.Fprintf(w, `{"date":"20261223","next":2,"contents":[%s,{"illust_id":99,"url":"https://evil.example/x.jpg"},{"illust_id":98,"url":"https://s.pximg.net/common/images/limit_unviewable_s.png"}]}`, contents(1, 3))
		case "2": // 与第一页有一个重复作品
			fmt.Fprintf(w, `{"date":"20261223","next":false,"contents":[%s]}`, contents(3, 3))
		default:
			t.Errorf("不应请求第 %s 页", q.Get("p"))
		}
	})
	r, err := c.Ranking(context.Background(), "illust", 100)
	if err != nil {
		t.Fatal(err)
	}
	if r.Date != "2026-12-23" || len(r.Artworks) != 5 || len(pages) != 2 {
		t.Fatalf("结果不符合预期: %+v, pages=%v", r, pages)
	}
	if a := r.Artworks[0]; a.ID != 1 || a.PageCount != 3 || a.Height != 2 {
		t.Errorf("作品解析错误: %+v", a)
	}

	pages = nil
	if r, err = c.Ranking(context.Background(), "illust", 2); err != nil || len(r.Artworks) != 2 || len(pages) != 1 {
		t.Errorf("limit 未生效: %v, %v, pages=%v", r, err, pages)
	}
}

func TestRankingSkipsWithoutFilling(t *testing.T) {
	hidden := func(rank int) string {
		return fmt.Sprintf(`{"illust_id":%d,"url":"https://s.pximg.net/common/images/limit_unviewable_s.png","rank":%d}`, rank, rank)
	}
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("p") == "1" { // 第 1、3、6 名无法查看
			fmt.Fprintf(w, `{"date":"20261223","next":2,"contents":[%s,%s,%s,%s,%s]}`, hidden(1), contents(2, 1), hidden(3), contents(4, 2), hidden(6))
			return
		}
		fmt.Fprintf(w, `{"date":"20261223","next":false,"contents":[%s]}`, contents(7, 3))
	})
	for limit, want := range map[int]string{1: "[2]", 3: "[2]", 4: "[2 4]", 5: "[2 4 5]", 6: "[2 4 5]", 8: "[2 4 5 7 8]", 50: "[2 4 5 7 8 9]"} {
		r, err := c.Ranking(context.Background(), "", limit)
		if err != nil {
			t.Fatal(err)
		}
		var ranks []int
		for _, a := range r.Artworks {
			ranks = append(ranks, a.Rank)
		}
		if got := fmt.Sprint(ranks); got != want {
			t.Errorf("前 %d 名应为 %s，实际为 %s", limit, want, got)
		}
	}
}

func TestRankingErrors(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"翻页时日期变化": func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Query().Get("p")
			n := int(p[0] - '0')
			fmt.Fprintf(w, `{"date":"2026122%s","next":2,"contents":[%s]}`, p, contents(n*10, 3))
		},
		"接口报错":    func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"error":"範囲外です"}`) },
		"返回网页":    func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `<html>`) },
		"日期异常":    func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"date":"?","contents":[]}`) },
		"没有作品":    func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"date":"20261223","contents":[]}`) },
		"状态码 503": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) },
	} {
		t.Run(name, func(t *testing.T) {
			if r, err := newTestClient(t, h).Ranking(context.Background(), "", 50); err == nil {
				t.Errorf("应当返回错误，实际为 %+v", r)
			}
		})
	}
}

func TestDownload(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.jpg":
			io.WriteString(w, "data")
		case "/short.jpg":
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, "data")
		case "/redirect.jpg":
			http.Redirect(w, r, "http://169.254.169.254/latest", http.StatusFound)
		default:
			w.WriteHeader(404)
		}
	})
	ctx := context.Background()
	if b, err := c.Download(ctx, c.baseURL+"/ok.jpg"); err != nil || string(b) != "data" {
		t.Errorf("下载失败: %q %v", b, err)
	}
	if _, err := c.Download(ctx, c.baseURL+"/short.jpg"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("下载不完整时应当报错，实际为 %v", err)
	}
	if _, err := c.Download(ctx, c.baseURL+"/redirect.jpg"); err == nil {
		t.Error("不应跟随到站外的重定向")
	}
	var status *StatusError
	if _, err := c.Download(ctx, c.baseURL+"/none.jpg"); !errors.As(err, &status) || status.Code != 404 {
		t.Errorf("应当返回 404，实际为 %v", err)
	}
	for _, u := range []string{"https://evil.example/a.jpg", "https://pximg.net.evil.example/a.jpg", "file:///etc/passwd"} {
		if _, err := c.Download(ctx, u); err == nil {
			t.Errorf("应当拒绝下载 %s", u)
		}
	}
	if err := New(nil).checkImageURL("http://i.pximg.net/a.jpg"); err == nil {
		t.Error("正式环境应当只接受 https")
	}
}

func TestProxyURL(t *testing.T) {
	if got := ProxyURL("https://i.pximg.net/c/a.jpg"); got != "https://i.pixiv.re/c/a.jpg" {
		t.Error(got)
	}
}
