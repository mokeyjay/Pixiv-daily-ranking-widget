package refresher

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // 注册 PNG 解码器
	"net/url"
	"path"
	"regexp"
	"strings"
)

const (
	jpegQuality = 90
	maxPixels   = 50_000_000
)

var unsafeNameChars = regexp.MustCompile(`[^0-9A-Za-z_-]+`)

// processImage 完整解码一次图片以确认它没有损坏，并在需要时压缩。
func processImage(data []byte, compress bool) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("不是有效的图片: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPixels/cfg.Height {
		return nil, errors.New("图片尺寸异常")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("图片已损坏: %w", err)
	}
	if !compress || format != "jpeg" {
		return data, nil
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, fmt.Errorf("压缩图片: %w", err)
	}
	if buf.Len() >= len(data) {
		return data, nil
	}
	return buf.Bytes(), nil
}

// imageName 根据 Pixiv 图片地址生成文件名。
//
// 作者更换图片后，新旧地址的文件名相同、只有路径中的日期不同，
// 因此要加上完整地址的摘要，否则会一直展示旧图。
func imageName(sourceURL string) string {
	base, ext := "image", ".jpg"
	if u, err := url.Parse(sourceURL); err == nil {
		base = path.Base(u.Path)
		if strings.EqualFold(path.Ext(base), ".png") {
			ext = ".png"
		}
		base = strings.TrimSuffix(base, path.Ext(base))
	}
	base = strings.Trim(unsafeNameChars.ReplaceAllString(base, ""), "_-")
	sum := sha256.Sum256([]byte(sourceURL))
	if base == "" {
		base = "image"
	}
	return base + "-" + hex.EncodeToString(sum[:4]) + ext
}
