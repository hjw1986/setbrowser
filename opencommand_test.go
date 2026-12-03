package main

import "testing"

func TestBuildOpenCommand(t *testing.T) {
	cases := []struct {
		name, exe, home, link, want string
	}{
		{
			name: "先开首页再开原链接",
			exe:  `C:\Program Files\Quark\quark.exe`,
			home: "https://www.baidu.com",
			link: "%1",
			want: `"C:\Program Files\Quark\quark.exe" "https://www.baidu.com" "%1"`,
		},
		{
			name: "未设置首页：只开原链接",
			exe:  `C:\q\quark.exe`,
			home: "",
			link: "%1",
			want: `"C:\q\quark.exe" "%1"`,
		},
		{
			name: "首页为空白：只开原链接",
			exe:  `C:\q\quark.exe`,
			home: "   ",
			link: "%1",
			want: `"C:\q\quark.exe" "%1"`,
		},
		{
			name: "首页之后固定网址",
			exe:  `C:\q\quark.exe`,
			home: "https://www.baidu.com",
			link: "https://www.example.com",
			want: `"C:\q\quark.exe" "https://www.baidu.com" "https://www.example.com"`,
		},
	}
	for _, c := range cases {
		if got := buildOpenCommand(c.exe, c.home, c.link); got != c.want {
			t.Errorf("%s: buildOpenCommand() = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBuildLauncherCommand(t *testing.T) {
	cases := []struct {
		name, self, want string
	}{
		{"普通路径", `C:\tools\setbrowser.exe`, `"C:\tools\setbrowser.exe" --open "%1"`},
		{"含空格路径", `C:\Program Files\setbrowser\setbrowser.exe`, `"C:\Program Files\setbrowser\setbrowser.exe" --open "%1"`},
		{"两端空白", "  C:\\a\\b.exe  ", `"C:\a\b.exe" --open "%1"`},
	}
	for _, c := range cases {
		if got := buildLauncherCommand(c.self); got != c.want {
			t.Errorf("%s: buildLauncherCommand() = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNormalizeHomeMode(t *testing.T) {
	cases := []struct{ in, want string }{
		{"always", "always"},
		{"ALWAYS", "always"},
		{"every", "always"},
		{"  Each  ", "always"},
		{"once", "once"},
		{"", "once"},
		{"   ", "once"},
		{"what", "once"},
	}
	for _, c := range cases {
		if got := normalizeHomeMode(c.in); got != c.want {
			t.Errorf("normalizeHomeMode(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestShouldOpenHome(t *testing.T) {
	cases := []struct {
		name          string
		home, mode    string
		running, want bool
	}{
		{"浏览器未运行：开首页", "https://www.baidu.com", "once", false, true},
		{"浏览器已在运行：不开首页", "https://www.baidu.com", "once", true, false},
		{"always：运行中也开首页", "https://www.baidu.com", "always", true, true},
		{"always：未运行也开首页", "https://www.baidu.com", "always", false, true},
		{"mode 空值按 once：运行中不开", "https://www.baidu.com", "", true, false},
		{"mode 空值按 once：未运行开", "https://www.baidu.com", "", false, true},
		{"首页为空：不开", "", "always", false, false},
		{"首页为空白：不开", "   ", "once", false, false},
		{"home_url=none 由上层置空：不开", "", "once", true, false},
		{"大小写 ALWAYS：运行中也开", "https://a.com", "ALWAYS", true, true},
	}
	for _, c := range cases {
		if got := shouldOpenHome(c.home, c.mode, c.running); got != c.want {
			t.Errorf("%s: shouldOpenHome(%q, %q, %v) = %v, want %v",
				c.name, c.home, c.mode, c.running, got, c.want)
		}
	}
}
