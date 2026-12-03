// 全盘扫描兜底的单元测试（与平台无关，可在任意系统上运行）。
package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFilterExeNames(t *testing.T) {
	got := filterExeNames(
		[]string{"chrome", "谷歌浏览器", "quark"},
		[]string{"custom.exe"},
		"chrome.exe",
	)
	want := map[string]bool{"custom.exe": true, "chrome.exe": true, "quark.exe": true}
	if len(got) != len(want) {
		t.Fatalf("filterExeNames 得到 %v，期望 %d 项", got, len(want))
	}
	for _, g := range got {
		if !want[g] {
			t.Fatalf("filterExeNames 出现意外项: %q（全部: %v）", g, got)
		}
	}
}

func TestIsLikelyExeName(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"chrome.exe", true},
		{"msedge.exe", true},
		{"360se.exe", true},
		{"GoogleChrome.exe", true},
		{"谷歌浏览器.exe", false},   // 非 ASCII
		{"browser.exe", false}, // 通用词
		{"exe", false},         // 缺后缀
		{"a.exe", false},       // 主体过短
		{"has space.exe", false},
	}
	for _, c := range cases {
		if got := isLikelyExeName(c.in); got != c.want {
			t.Errorf("isLikelyExeName(%q) = %v，期望 %v", c.in, got, c.want)
		}
	}
}

func mustWrite(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestFindExeUnderRootsQuickHit(t *testing.T) {
	root := t.TempDir()
	want := filepath.Join(root, "Program Files", "Google", "Chrome", "Application", "chrome.exe")
	mustWrite(t, want)

	got, ok := findExeUnderRoots([]string{root}, []string{"chrome.exe"}, 4, time.Time{})
	if !ok || got != want {
		t.Fatalf("期望命中 %q，实际 (%q, %v)", want, got, ok)
	}
}

func TestFindExeUnderRootsDepthLimit(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "a", "b", "c", "d", "e", "chrome.exe")
	mustWrite(t, deep)

	if _, ok := findExeUnderRoots([]string{root}, []string{"chrome.exe"}, 4, time.Time{}); ok {
		t.Fatalf("深度 4 不应命中 %q（在更深一层）", deep)
	}
	if got, ok := findExeUnderRoots([]string{root}, []string{"chrome.exe"}, 5, time.Time{}); !ok || got != deep {
		t.Fatalf("深度 5 应命中 %q，实际 (%q, %v)", deep, got, ok)
	}
}

func TestFindExeUnderRootsSkipsSystemDirs(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "Windows", "System32", "chrome.exe"))
	mustWrite(t, filepath.Join(root, "$Recycle.Bin", "chrome.exe"))

	if got, ok := findExeUnderRoots([]string{root}, []string{"chrome.exe"}, 6, time.Time{}); ok {
		t.Fatalf("系统/回收站目录应被跳过，实际命中 %q", got)
	}
}

func TestFindExeUnderRootsPrefersInstallDir(t *testing.T) {
	root := t.TempDir()
	loose := filepath.Join(root, "somewhere", "chrome.exe")
	good := filepath.Join(root, "Program Files", "Google", "Chrome", "Application", "chrome.exe")
	mustWrite(t, loose)
	mustWrite(t, good)

	if got, ok := findExeUnderRoots([]string{root}, []string{"chrome.exe"}, 6, time.Time{}); !ok || got != good {
		t.Fatalf("应优先返回正规安装目录 %q，实际 (%q, %v)", good, got, ok)
	}
}

func TestFindExeUnderRootsNoNames(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "chrome.exe"))
	if _, ok := findExeUnderRoots([]string{root}, nil, 4, time.Time{}); ok {
		t.Fatal("候选名字为空时不应命中")
	}
}

func TestFindExeUnderRootsDeadline(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "somewhere", "chrome.exe"))

	expired := time.Now().Add(-time.Second)
	if _, ok := findExeUnderRoots([]string{root}, []string{"chrome.exe"}, 4, expired); ok {
		t.Fatal("deadline 已过期时不应继续扫描并命中")
	}
}

func TestFindExeUnderRootsMultipleRoots(t *testing.T) {
	r1 := t.TempDir()
	r2 := t.TempDir()
	want := filepath.Join(r2, "Google", "Chrome", "Application", "chrome.exe")
	mustWrite(t, want)

	got, ok := findExeUnderRoots([]string{r1, r2}, []string{"chrome.exe"}, 4, time.Time{})
	if !ok || got != want {
		t.Fatalf("应在第二个根目录命中 %q，实际 (%q, %v)", want, got, ok)
	}
}
