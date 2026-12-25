package imagehost

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/config"
)

func newS3(t *testing.T, h http.HandlerFunc) *S3 {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	endpoint, _ := url.Parse(srv.URL + "/")
	s, err := NewS3(config.S3{
		Endpoint: endpoint, Region: "auto", Bucket: "bucket", AccessKey: "ak", SecretKey: "sk",
		PublicURL: srv.URL + "/public/", Prefix: "pixiv/", Style: "auto",
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestS3Upload(t *testing.T) {
	var put, get int
	s := newS3(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet { // 公开访问检查
			get++
			return
		}
		put++
		body, _ := io.ReadAll(r.Body)
		sum := md5.Sum([]byte("data"))
		if r.Method != http.MethodPut || r.URL.Path != "/bucket/pixiv/a.jpg" || string(body) != "data" ||
			r.Header.Get("Content-Type") != "image/jpeg" || r.Header.Get("Content-Md5") != base64.StdEncoding.EncodeToString(sum[:]) {
			t.Errorf("请求不符合预期: %s %s %q %v", r.Method, r.URL, body, r.Header)
		}
		// 这些特性并非所有兼容 S3 的服务都支持，升级 SDK 后也不能出现
		for name := range r.Header {
			if strings.Contains(strings.ToLower(name), "checksum") || strings.EqualFold(name, "X-Amz-Trailer") {
				t.Errorf("不应发送请求头 %s", name)
			}
		}
		if r.Header.Get("X-Amz-Content-Sha256") != "UNSIGNED-PAYLOAD" {
			t.Errorf("不应使用分块签名: %s", r.Header.Get("X-Amz-Content-Sha256"))
		}
	})
	for range 2 {
		got, err := s.Upload(context.Background(), "a.jpg", []byte("data"))
		if err != nil || !strings.HasSuffix(got, "/public/pixiv/a.jpg") || !s.Valid(got) {
			t.Fatalf("得到 %q, %v", got, err)
		}
	}
	if put != 2 || get != 1 {
		t.Errorf("公开访问检查应当只执行一次: put=%d get=%d", put, get)
	}
}

func TestS3Errors(t *testing.T) {
	for code, tc := range map[string]struct {
		status    int
		permanent bool
	}{
		"AccessDenied":          {403, true},
		"SignatureDoesNotMatch": {403, true},
		"NoSuchBucket":          {404, true},
		"SlowDown":              {503, false},
	} {
		calls := 0
		s := newS3(t, func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(tc.status)
			io.WriteString(w, `<?xml version="1.0"?><Error><Code>`+code+`</Code><Message>m</Message></Error>`)
		})
		_, err := s.Upload(context.Background(), "a.jpg", []byte("data"))
		_, permanent := errors.AsType[*PermanentError](err)
		if err == nil || permanent != tc.permanent || calls != 1 {
			t.Errorf("%s: 是否永久错误应为 %v，实际 %v，请求 %d 次: %v", code, tc.permanent, permanent, calls, err)
		}
	}
}

func TestS3Remove(t *testing.T) {
	var deleted []string
	s := newS3(t, func(w http.ResponseWriter, r *http.Request) {
		deleted = append(deleted, r.Method+" "+r.URL.Path)
		w.WriteHeader(204)
	})
	if err := s.Remove(context.Background(), s.base+"a.jpg"); err != nil || len(deleted) != 1 || deleted[0] != "DELETE /bucket/pixiv/a.jpg" {
		t.Errorf("删除请求不符合预期: %v %v", deleted, err)
	}
	for _, value := range []string{"", s.base, s.base + "../other.jpg", "https://other.example/pixiv/a.jpg"} {
		if s.Valid(value) || s.Remove(context.Background(), value) == nil {
			t.Errorf("不属于当前配置的地址应当被拒绝: %q", value)
		}
	}
	if len(deleted) != 1 {
		t.Errorf("不应发出多余的删除请求: %v", deleted)
	}
}
