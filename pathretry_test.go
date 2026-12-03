// “同一相对路径、盘符不同”定点重试的单元测试（与平台无关，可在任意系统上运行）。
package main

import (
	"strings"
	"testing"
)

func TestSplitDriveLetter(t *testing.T) {
	cases := []struct {
		in     string
		letter string
		rest   string
		ok     bool
	}{
		{`G:\通用工具\谷歌浏览器\win10\chrome.exe`, "G", `\通用工具\谷歌浏览器\win10\chrome.exe`, true},
		{`y:\a\b.exe`, "Y", `\a\b.exe`, true},
		{`Y:`, "Y", `\`, true},
		{`Y:\`, "Y", `\`, true},
		{`G:/通用工具/chrome.exe`, "G", `/通用工具/chrome.exe`, true},
		{`\\server\share\a.exe`, "", `\\server\share\a.exe`, false},
		{`chrome.exe`, "", "chrome.exe", false},
		{`http:xxx`, "", "http:xxx", false},
	}
	for _, c := range cases {
		l, r, ok := splitDriveLetter(c.in)
		if l != c.letter || r != c.rest || ok != c.ok {
			t.Errorf("splitDriveLetter(%q) = (%q,%q,%v)，期望 (%q,%q,%v)",
				c.in, l, r, ok, c.letter, c.rest, c.ok)
		}
	}
}

func TestDriveLetterOf(t *testing.T) {
	cases := map[string]string{
		`Y:\`:     "Y",
		`y:`:      "Y",
		`Y`:       "Y",
		`Z:\dir`:  "Z",
		`label`:   "",
		`\\srv\a`: "",
		``:        "",
	}
	for in, want := range cases {
		if got := driveLetterOf(in); got != want {
			t.Errorf("driveLetterOf(%q) = %q，期望 %q", in, got, want)
		}
	}
}

// 核心场景：配置写 G 盘，实际装在 Y 盘，相对路径完全一致。
func TestRetryPathOnOtherDrivesHit(t *testing.T) {
	want := `Y:\通用工具\谷歌浏览器\win10\chrome.exe`
	exists := func(p string) bool { return p == want }
	hit, tried, ok := retryPathOnOtherDrives(
		`G:\通用工具\谷歌浏览器\win10\chrome.exe`,
		[]string{`C:\`, `G:\`, `Y:\`, `Z:\`},
		exists,
	)
	if !ok || hit != want {
		t.Fatalf("期望命中 %s，实际 (%q,%v)", want, hit, ok)
	}
	for _, p := range tried {
		if strings.HasPrefix(p, "G:") {
			t.Errorf("不应把自己所在的 G 盘再试一遍: %v", tried)
		}
	}
	if tried[len(tried)-1] != want {
		t.Errorf("命中项应是最后一个尝试的路径，实际 tried=%v", tried)
	}
}

// search_roots 里可能只写盘符字母，也要认。
func TestRetryPathOnOtherDrivesBareLetterRoots(t *testing.T) {
	exists := func(p string) bool { return p == `Z:\通用工具\谷歌浏览器\win10\chrome.exe` }
	hit, _, ok := retryPathOnOtherDrives(
		`G:\通用工具\谷歌浏览器\win10\chrome.exe`,
		[]string{"Y", "Z"},
		exists,
	)
	if !ok || hit != `Z:\通用工具\谷歌浏览器\win10\chrome.exe` {
		t.Fatalf("期望在 Z 盘命中，实际 (%q,%v)", hit, ok)
	}
}

func TestRetryPathOnOtherDrivesNoHit(t *testing.T) {
	exists := func(string) bool { return false }
	hit, tried, ok := retryPathOnOtherDrives(
		`G:\通用工具\谷歌浏览器\win10\chrome.exe`,
		[]string{`C:\`, `D:\`, `Y:\`},
		exists,
	)
	if ok || hit != "" {
		t.Fatalf("不应命中，实际 (%q,%v)", hit, ok)
	}
	if len(tried) != 3 {
		t.Fatalf("应尝试 C/D/Y 三个盘，实际 %v", tried)
	}
}

func TestRetryPathOnOtherDrivesNonDriveCandidate(t *testing.T) {
	exists := func(string) bool { return true }
	for _, in := range []string{`\\server\share\a.exe`, `chrome.exe`, ``} {
		if hit, _, ok := retryPathOnOtherDrives(in, []string{`C:\`, `D:\`}, exists); ok || hit != "" {
			t.Errorf("非盘符路径 %q 不应参与换盘重试，实际 (%q,%v)", in, hit, ok)
		}
	}
}

// 盘符重复时不重复尝试。
func TestRetryPathOnOtherDrivesDedup(t *testing.T) {
	exists := func(string) bool { return false }
	_, tried, _ := retryPathOnOtherDrives(
		`G:\a\b.exe`,
		[]string{`Y:\`, `Y:`, `y:\`, `C:\`},
		exists,
	)
	if len(tried) != 2 {
		t.Fatalf("Y 与 C 各一次，实际 tried=%v", tried)
	}
}
