package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mokeyjay/Pixiv-daily-ranking-widget/internal/pixiv"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func state(date string) *State {
	return &State{Date: date, Items: []Item{{Artwork: pixiv.Artwork{ID: 1, Title: "标题"}, Image: Ref{"local", "a.jpg"}}}}
}

func TestStateSharedBetweenProcesses(t *testing.T) {
	a := open(t)
	b, err := Open(a.dir)
	if err != nil {
		t.Fatal(err)
	}
	if a.State() != nil {
		t.Fatal("初始状态应当为空")
	}
	for _, date := range []string{"2026-01-01", "2026-01-02"} {
		if err := b.SaveState(state(date)); err != nil {
			t.Fatal(err)
		}
		got := a.State()
		if got == nil || got.Date != date || got.Items[0].Title != "标题" || got.Items[0].Image.Value != "a.jpg" {
			t.Fatalf("应当读到另一方写入的 %s，实际为 %+v", date, got)
		}
		if a.State() != got {
			t.Error("文件未变化时应当使用缓存")
		}
	}
}

func TestTop(t *testing.T) {
	state := &State{}
	for _, rank := range []int{2, 4, 5, 51} {
		state.Items = append(state.Items, Item{Artwork: pixiv.Artwork{Rank: rank}})
	}
	// 数量不足时不用后面的名次补位，但至少返回一个
	for n, want := range map[int]int{1: 1, 3: 1, 4: 2, 50: 3, 51: 4, 500: 4} {
		if got := len(state.Top(n)); got != want {
			t.Errorf("Top(%d) 应当有 %d 个，实际为 %d 个", n, want, got)
		}
	}
}

func TestCorruptState(t *testing.T) {
	for name, content := range map[string]string{"截断": `{"date":"2026-`, "空对象": `{}`, "空文件": ``} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			path := filepath.Join(s.dir, stateFile)
			os.WriteFile(path, []byte(content), 0o644)
			if s.State() != nil {
				t.Fatal("损坏的数据应当被忽略")
			}
			if _, err := os.Stat(path + ".corrupt"); err != nil {
				t.Error("应当保留损坏的文件以便排查")
			}
			if err := s.SaveState(state("2026-01-01")); err != nil || s.State() == nil {
				t.Errorf("应当可以重建: %v", err)
			}
		})
	}
}

func TestLock(t *testing.T) {
	a := open(t)
	b, _ := Open(a.dir)
	unlock, err := a.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Lock(); !errors.Is(err, ErrLocked) {
		t.Errorf("应当返回 ErrLocked，实际为 %v", err)
	}
	unlock()
	unlock, err = b.Lock()
	if err != nil {
		t.Fatalf("释放后应当可以重新获取: %v", err)
	}
	unlock()
}

func TestImageNames(t *testing.T) {
	s := open(t)
	for _, name := range []string{"../ranking.json", "..", "a/b.jpg", `a\b.jpg`, ".tmp-1.jpg", "a.php", "a.jpg\x00", ""} {
		if _, ok := s.ImagePath(name); ok {
			t.Errorf("应当拒绝文件名 %q", name)
		}
		if err := s.SaveImage(name, []byte("x")); err == nil {
			t.Errorf("应当拒绝写入 %q", name)
		}
	}
	if err := s.SaveImage("1_p0-ab.jpg", []byte("x")); err != nil || !s.HasImage("1_p0-ab.jpg") {
		t.Errorf("写入失败: %v", err)
	}
}

func TestCleanImages(t *testing.T) {
	s := open(t)
	old := time.Now().Add(-48 * time.Hour)
	for _, name := range []string{"keep.jpg", "old.jpg", "new.jpg", ".tmp-123", "user.txt"} {
		path := filepath.Join(s.dir, imagesDir, name)
		os.WriteFile(path, []byte("x"), 0o644)
		if name != "new.jpg" {
			os.Chtimes(path, old, old)
		}
	}
	n, err := s.CleanImages(map[string]bool{"keep.jpg": true}, 24*time.Hour)
	if err != nil || n != 2 {
		t.Fatalf("应当删除 2 个文件，实际为 %d, %v", n, err)
	}
	for name, want := range map[string]bool{"keep.jpg": true, "old.jpg": false, "new.jpg": true, ".tmp-123": false, "user.txt": true} {
		if _, err := os.Stat(filepath.Join(s.dir, imagesDir, name)); (err == nil) != want {
			t.Errorf("%s 是否存在应为 %v", name, want)
		}
	}
}

func TestOpenUnwritable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root 不受权限限制")
	}
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, imagesDir), 0o755)
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if _, err := Open(dir); err == nil {
		t.Error("目录不可写时应当报错")
	}
}
