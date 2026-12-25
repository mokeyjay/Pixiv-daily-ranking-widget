package imagehost

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"time"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/config"
)

const seeEndpoint = "https://s.ee/api/v1/file/upload"

// See 是 S.EE 图床，即原来的 sm.ms。
//
// 接口文档：https://s.ee/docs/zh-CN/developers/smms-compatibility/
type See struct {
	token    string
	endpoint string
	http     *http.Client
}

// NewSee 创建 S.EE 图床。
func NewSee(token string) *See {
	return &See{
		token:    token,
		endpoint: seeEndpoint,
		http: &http.Client{
			Timeout: 60 * time.Second,
			// 上传接口不应该重定向。跟随它可能会把 token 带到别处。
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Name 实现 Host。
func (*See) Name() string { return config.HostSee }

// Upload 实现 Host，返回图片 url。
func (s *See) Upload(ctx context.Context, name string, data []byte) (string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		return "", err
	}
	part.Write(data)
	form.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", s.token)

	resp, err := s.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}

	var result struct {
		Message string `json:"message"`
		Data    struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	// data 在出错时是空字符串，解析失败属于正常情况，靠下面的 url 判断是否成功。
	_ = json.Unmarshal(raw, &result)

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "", &PermanentError{errors.New("token 无效或没有权限")}
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("HTTP 状态码 %d: %s", resp.StatusCode, result.Message)
	}
	if u, err := url.Parse(result.Data.URL); err != nil || u.Scheme != "https" || u.Host == "" {
		return "", fmt.Errorf("返回值中没有图片地址: %s", result.Message)
	}
	return result.Data.URL, nil
}
