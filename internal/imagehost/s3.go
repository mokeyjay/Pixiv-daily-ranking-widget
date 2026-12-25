package imagehost

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/config"
)

const s3Timeout = time.Minute

// 重试也无济于事的错误码。
var s3PermanentCodes = []string{
	minio.AccessDenied, minio.NoSuchBucket, "InvalidAccessKeyId", "SignatureDoesNotMatch", "InvalidBucketName", "AuthorizationHeaderMalformed",
}

// S3 把图片保存到兼容 S3 协议的对象存储。
type S3 struct {
	client *minio.Client
	bucket string
	prefix string
	base   string // 图片地址中文件名之前的部分

	checkPublic sync.Once
}

// NewS3 创建对象存储图床。
func NewS3(cfg config.S3) (*S3, error) {
	lookup := map[string]minio.BucketLookupType{
		"auto":    minio.BucketLookupAuto,
		"path":    minio.BucketLookupPath,
		"virtual": minio.BucketLookupDNS,
	}[cfg.Style]
	client, err := minio.New(cfg.Endpoint.Host, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure:       cfg.Endpoint.Scheme == "https",
		Region:       cfg.Region,
		BucketLookup: lookup,
		MaxRetries:   1, // 重试由调用方统一负责
	})
	if err != nil {
		return nil, err
	}
	return &S3{client: client, bucket: cfg.Bucket, prefix: cfg.Prefix, base: cfg.PublicURL + cfg.Prefix}, nil
}

// Name 实现 Host。
func (*S3) Name() string { return config.HostS3 }

// Upload 实现 Host，返回图片 url。
func (s *S3) Upload(ctx context.Context, name string, data []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, s3Timeout)
	defer cancel()

	_, err := s.client.PutObject(ctx, s.bucket, s.prefix+name, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType:  mime.TypeByExtension(path.Ext(name)),
		CacheControl: "public, max-age=31536000, immutable",
		// 使用最普通的 PUT 请求，并以 Content-MD5 校验完整性。
		// 分块签名和 x-amz-checksum 系列请求头并非所有兼容 S3 的服务都支持。
		DisableMultipart:     true,
		DisableContentSha256: true,
		SendContentMd5:       true,
	})
	if err != nil {
		return "", s3Error(err)
	}

	imageURL := s.base + name
	s.checkPublic.Do(func() { warnIfNotPublic(ctx, imageURL) })
	return imageURL, nil
}

// Valid 实现 Host。更换 bucket、域名或前缀后，旧地址不再有效。
func (s *S3) Valid(value string) bool {
	name, ok := strings.CutPrefix(value, s.base)
	return ok && name != "" && !strings.Contains(name, "/")
}

// Remove 实现 Remover。
func (s *S3) Remove(ctx context.Context, value string) error {
	if !s.Valid(value) {
		return fmt.Errorf("图片不属于当前配置的对象存储: %s", value)
	}
	ctx, cancel := context.WithTimeout(ctx, s3Timeout)
	defer cancel()
	return s3Error(s.client.RemoveObject(ctx, s.bucket, s.prefix+strings.TrimPrefix(value, s.base), minio.RemoveObjectOptions{}))
}

func s3Error(err error) error {
	if err == nil {
		return nil
	}
	if code := minio.ToErrorResponse(err).Code; slices.Contains(s3PermanentCodes, code) {
		return &PermanentError{fmt.Errorf("%s: %w", code, err)}
	}
	return err
}

// warnIfNotPublic 检查上传后的图片能否公开访问。
// 忘记开放公共读或填错公开地址时，上传会成功但访客看不到图片，很难察觉。
// 服务器自身可能无法访问公开地址，因此只提示，不视为失败。
func warnIfNotPublic(ctx context.Context, imageURL string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("无法确认图片能否公开访问", "url", imageURL, "error", err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		slog.Warn("图片已上传，但无法公开访问。请检查 bucket 是否允许公共读、S3_PUBLIC_URL 是否正确", "url", imageURL, "status", resp.StatusCode)
	}
}
