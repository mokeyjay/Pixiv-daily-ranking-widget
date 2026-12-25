package imagehost

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSeeUpload(t *testing.T) {
	for name, tc := range map[string]struct {
		code      int
		body      string
		want      string
		permanent bool
	}{
		"成功":       {200, `{"code":200,"data":{"url":"https://i.see.you/a.jpg"},"message":"success"}`, "https://i.see.you/a.jpg", false},
		"token 无效": {401, `{"code":-1,"message":"Unauthorized","data":""}`, "", true}, // 实测的真实返回值
		"服务器错误":    {500, `oops`, "", false},
		"没有地址":     {200, `{"code":1,"message":"quota","data":""}`, "", false},
		"地址不安全":    {200, `{"data":{"url":"javascript:alert(1)"}}`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				f, h, err := r.FormFile("file")
				if err != nil {
					t.Fatal(err)
				}
				if b, _ := io.ReadAll(f); string(b) != "data" || h.Filename != "a.jpg" || r.Header.Get("Authorization") != "tok" {
					t.Errorf("请求不符合预期: %q %q %v", b, h.Filename, r.Header)
				}
				w.WriteHeader(tc.code)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			s := NewSee("tok")
			s.endpoint = srv.URL
			got, err := s.Upload(context.Background(), "a.jpg", []byte("data"))
			if got != tc.want || (err == nil) != (tc.want != "") {
				t.Errorf("得到 %q, %v", got, err)
			}
			if _, ok := errors.AsType[*PermanentError](err); ok != tc.permanent {
				t.Errorf("是否为永久错误应为 %v: %v", tc.permanent, err)
			}
		})
	}
}
