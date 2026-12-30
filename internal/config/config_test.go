package config

import (
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
)

func load(env map[string]string) (*Config, error) {
	return Load(func(name string) string { return env[name] })
}

func TestDefaults(t *testing.T) {
	c, err := load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Limit != 50 || !c.Service || !c.Compress || !c.ClearOverdue || c.BackgroundColor != "transparent" ||
		c.RefreshInterval != 30*time.Minute || !slices.Equal(c.ImageHosting, []string{"local"}) || c.LogLevel != slog.LevelInfo {
		t.Errorf("默认值不符合预期: %+v", c)
	}
}

func TestValues(t *testing.T) {
	c, err := load(map[string]string{
		"URL": "https://example.com/pixiv", "LIMIT": "10", "SERVICE": "False", "PROXY": "127.0.0.1:1080",
		"IMAGE_HOSTING": " S3, local,s3", "S3_ENDPOINT": "https://s3.example", "S3_BUCKET": "b", "S3_ACCESS_KEY": "ak", "S3_SECRET_KEY": "sk", "S3_PUBLIC_URL": "https://cdn.example", "S3_PREFIX": "/a/b/", "LOG_LEVEL": "DEBUG", "PIXIV_PHPSESSID": "123_aB9", "BACKGROUND_COLOR": "rgba(0, 0, 0, .5)",
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.URL != "https://example.com/pixiv/" || c.Limit != 10 || c.Service || c.Proxy.String() != "http://127.0.0.1:1080" ||
		!slices.Equal(c.ImageHosting, []string{"s3", "local"}) || c.LogLevel != slog.LevelDebug || c.Session != "123_aB9" ||
		c.S3.Endpoint.Host != "s3.example" || c.S3.PublicURL != "https://cdn.example/" || c.S3.Prefix != "a/b/" || c.S3.Style != "auto" {
		t.Errorf("解析结果不符合预期: %+v", c)
	}
}

func TestInvalid(t *testing.T) {
	for name, value := range map[string]string{
		"LIMIT":            "501",
		"SERVICE":          "maybe",
		"RANKING_TYPE":     "novel",
		"REFRESH_INTERVAL": "1s",
		"URL":              "example.com",
		"BACKGROUND_COLOR": "red;} body{display:none",
		"HEADER_SCRIPT":    "<script>alert(1)</script>",
		"IMAGE_HOSTING":    "catbox",
		"LOG_LEVEL":        "loud",
	} {
		if _, err := load(map[string]string{name: value}); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%q 应当报错并指出配置项，实际为 %v", name, value, err)
		}
	}
	_, err := load(map[string]string{"IMAGE_HOSTING": "s3", "S3_PREFIX": "../a", "S3_ADDRESSING_STYLE": "x"})
	for _, name := range []string{"S3_ENDPOINT", "S3_BUCKET", "S3_ACCESS_KEY", "S3_SECRET_KEY", "S3_PUBLIC_URL", "S3_PREFIX", "S3_ADDRESSING_STYLE"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("启用 s3 但 %s 缺失或有误时应当报错，实际为 %v", name, err)
		}
	}
	if _, err := load(map[string]string{"PROXY": "ftp://user:secret@host"}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("代理报错不应泄露密码，实际为 %v", err)
	}
	for _, session := range []string{"PHPSESSID=123_secret", "guestsecret", "123_secret; a=b"} {
		if _, err := load(map[string]string{"PIXIV_PHPSESSID": session}); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("PIXIV_PHPSESSID 格式有误时应当报错且不泄露它的值，实际为 %v", err)
		}
	}
	// 多个错误要一次性全部报告
	if _, err := load(map[string]string{"LIMIT": "0", "URL": "x"}); !strings.Contains(err.Error(), "LIMIT") || !strings.Contains(err.Error(), "URL") {
		t.Errorf("应当同时报告多个错误，实际为 %v", err)
	}
}
