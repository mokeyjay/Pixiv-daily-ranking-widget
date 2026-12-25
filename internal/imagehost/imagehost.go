// Package imagehost 实现各个图床。
//
// 新增图床时，实现 Host 接口并在 New 中注册即可。
package imagehost

import (
	"context"
	"fmt"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/config"
	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/store"
)

// Host 是一个图床。
type Host interface {
	// Name 返回图床名称，与 IMAGE_HOSTING 中的取值一致。
	Name() string
	// Upload 上传图片，返回值会作为 store.Ref 的 Value 保存。
	Upload(ctx context.Context, name string, data []byte) (string, error)
	// Valid 判断以前 Upload 的返回值现在是否仍然可用。返回 false 时图片会被重新上传。
	Valid(value string) bool
}

// Remover 由需要主动清理过期图片的图床实现。
type Remover interface {
	// Remove 删除以前上传的图片，value 是 Upload 的返回值。图片不存在时不算错误。
	Remove(ctx context.Context, value string) error
}

// PermanentError 表示重试也不会成功的错误，例如密钥无效。
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// New 按配置的优先级创建图床。
func New(cfg *config.Config, st *store.Store) ([]Host, error) {
	hosts := make([]Host, 0, len(cfg.ImageHosting))
	for _, name := range cfg.ImageHosting {
		switch name {
		case config.HostLocal:
			hosts = append(hosts, &Local{store: st})
		case config.HostS3:
			host, err := NewS3(cfg.S3)
			if err != nil {
				return nil, fmt.Errorf("初始化 s3 图床: %w", err)
			}
			hosts = append(hosts, host)
		default:
			return nil, fmt.Errorf("未知图床 %q", name)
		}
	}
	return hosts, nil
}

// Local 把图片保存在数据目录中，由本程序直接对外提供。
type Local struct{ store *store.Store }

// Name 实现 Host。
func (*Local) Name() string { return config.HostLocal }

// Upload 实现 Host，返回文件名。
func (l *Local) Upload(_ context.Context, name string, data []byte) (string, error) {
	return name, l.store.SaveImage(name, data)
}

// Valid 实现 Host。
func (l *Local) Valid(name string) bool { return l.store.HasImage(name) }
