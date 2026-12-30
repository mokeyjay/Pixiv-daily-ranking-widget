// Package store 负责数据目录的读写：排行榜状态、上传进度和本地图片。
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/pixiv"
)

const (
	stateFile    = "ranking.json"
	progressFile = "progress.json"
	lockFile     = "refresh.lock"
	imagesDir    = "images"
	tmpPrefix    = ".tmp-"
)

// ErrLocked 表示另一个进程正在刷新。
var ErrLocked = errors.New("另一个进程正在刷新排行榜")

var imageNamePattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]*\.(jpg|png)$`)

// Ref 指向一张已经托管好的图片。
// Host 为 local 时 Value 是文件名，其他图床则是完整 url。零值表示尚未托管成功。
type Ref struct {
	Host  string `json:"host,omitempty"`
	Value string `json:"value,omitempty"`
}

// Item 是一个作品及其图片。
type Item struct {
	pixiv.Artwork
	Image Ref `json:"image"`
}

// State 是当前对外展示的排行榜。
type State struct {
	Date      string    `json:"date"`
	Type      string    `json:"type"`
	Limit     int       `json:"limit"`             // 抓取时的数量上限，用于判断配置调大后是否需要重新抓取
	Session   string    `json:"session,omitempty"` // 抓取时所用登录会话的摘要，用于判断更换后是否需要重新抓取
	UpdatedAt time.Time `json:"updated_at"`
	Items     []Item    `json:"items"`
	Retired   []Retired `json:"retired,omitempty"` // 已下榜、等待从图床删除的图片
}

// Top 返回前 n 名。部分作品无法查看，因此数量可能少于 n，但至少会有一个。
func (s *State) Top(n int) []Item {
	for i, item := range s.Items {
		if i > 0 && (i >= n || item.Rank > n) {
			return s.Items[:i]
		}
	}
	return s.Items
}

// Retired 是一张已下榜的图片。
type Retired struct {
	Image Ref       `json:"image"`
	At    time.Time `json:"at"`
}

// Store 管理数据目录。
type Store struct {
	dir string

	mu    sync.Mutex
	state *State
	info  fs.FileInfo
}

// Open 打开数据目录，并确认它可以写入。
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, imagesDir), 0o755); err != nil {
		return nil, fmt.Errorf("创建数据目录: %w", err)
	}
	s := &Store{dir: dir}
	for _, d := range []string{dir, filepath.Join(dir, imagesDir)} {
		probe := filepath.Join(d, tmpPrefix+"probe")
		if err := os.WriteFile(probe, nil, 0o644); err != nil {
			return nil, fmt.Errorf("数据目录不可写，请检查权限: %w", err)
		}
		os.Remove(probe)
	}
	return s, nil
}

// State 返回当前排行榜，没有数据时返回 nil。返回值由多方共享，不可修改。
//
// 每次都会检查文件是否变化，因此能读到其他进程（例如 refresh 命令）写入的新数据。
func (s *Store) State() *State {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := filepath.Join(s.dir, stateFile)
	info, err := os.Stat(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Error("读取排行榜数据失败", "error", err)
			return s.state
		}
		s.state, s.info = nil, nil
		return nil
	}
	if s.info != nil && os.SameFile(s.info, info) && s.info.ModTime().Equal(info.ModTime()) && s.info.Size() == info.Size() {
		return s.state
	}

	state := &State{}
	if err := readJSON(path, state); err != nil || len(state.Items) == 0 || state.Date == "" {
		// 保留现场并当作没有数据处理，由下一次刷新重建。
		slog.Error("排行榜数据已损坏，将自动重建", "error", err)
		if err := os.Rename(path, path+".corrupt"); err != nil {
			slog.Error("无法移走损坏的数据", "error", err)
		}
		s.state, s.info = nil, nil
		return nil
	}
	s.state, s.info = state, info
	return state
}

// SaveState 原子地替换当前排行榜。
func (s *Store) SaveState(state *State) error {
	return s.writeJSON(stateFile, state)
}

// Progress 返回上次未完成的刷新中已经上传好的图片，键为 Pixiv 图片地址。
func (s *Store) Progress() map[string]Ref {
	progress := map[string]Ref{}
	err := readJSON(filepath.Join(s.dir, progressFile), &progress)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.Warn("忽略无法读取的上传进度", "error", err)
	}
	if err != nil || progress == nil {
		return map[string]Ref{}
	}
	return progress
}

// SaveProgress 保存上传进度，中断后可以从这里继续。
func (s *Store) SaveProgress(progress map[string]Ref) error {
	return s.writeJSON(progressFile, progress)
}

// ClearProgress 删除上传进度。
func (s *Store) ClearProgress() {
	os.Remove(filepath.Join(s.dir, progressFile))
}

// ImagePath 返回本地图片的路径。文件名不合法时返回 false，以此杜绝目录穿越。
func (s *Store) ImagePath(name string) (string, bool) {
	if !imageNamePattern.MatchString(name) {
		return "", false
	}
	return filepath.Join(s.dir, imagesDir, name), true
}

// HasImage 判断本地图片是否存在。写入是原子的，因此存在即完整。
func (s *Store) HasImage(name string) bool {
	path, ok := s.ImagePath(name)
	if !ok {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// SaveImage 原子地写入一张本地图片。
func (s *Store) SaveImage(name string, data []byte) error {
	path, ok := s.ImagePath(name)
	if !ok {
		return fmt.Errorf("图片文件名不合法: %q", name)
	}
	return writeAtomic(path, data)
}

// TouchImage 将图片的修改时间更新为当前时间，推迟它被清理的时间。
func (s *Store) TouchImage(name string) {
	if path, ok := s.ImagePath(name); ok {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
}

// CleanImages 删除不在 keep 中、且修改时间早于 maxAge 之前的图片及残留的临时文件。
func (s *Store) CleanImages(keep map[string]bool, maxAge time.Duration) (int, error) {
	dir := filepath.Join(s.dir, imagesDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	deadline := time.Now().Add(-maxAge)
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		ours := imageNamePattern.MatchString(name) || strings.HasPrefix(name, tmpPrefix)
		if keep[name] || !ours || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().After(deadline) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// Lock 获取跨进程的刷新锁。进程退出（包括崩溃）时由操作系统释放，不会留下死锁。
func (s *Store) Lock() (unlock func(), err error) {
	return lock(filepath.Join(s.dir, lockFile))
}

func (s *Store) writeJSON(name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.dir, name), data)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// writeAtomic 先写临时文件再改名，保证读者不会看到写了一半的内容。
func writeAtomic(path string, data []byte) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), tmpPrefix+"*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(0o644); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
