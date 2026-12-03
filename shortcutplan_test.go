package main

import "testing"

func TestPlanShortcut(t *testing.T) {
	const self = `C:\Tools\setbrowser\setbrowser.exe`
	const chrome = `G:\通用工具\谷歌浏览器\win10\chrome.exe`

	cases := []struct {
		name       string
		shortName  string
		shortTgt   string
		shortIcon  string
		browName   string
		browExe    string
		wantSkip   bool
		wantName   string
		wantTarget string
		wantIcon   string
	}{
		{
			name:     "全空走默认：目标与图标都是本程序",
			wantName: defaultShortcutName + ".lnk", wantTarget: self, wantIcon: self,
		},
		{
			name:      "用户场景：目标指向本程序，图标借用浏览器",
			shortName: "谷歌浏览器", shortIcon: "browser",
			browName: "Google Chrome", browExe: chrome,
			wantName: "谷歌浏览器.lnk", wantTarget: self, wantIcon: chrome,
		},
		{
			name:      "shortcut_name=none 跳过创建",
			shortName: "none", wantSkip: true,
		},
		{
			name:     "目标与图标都指向浏览器，名字沿用浏览器名",
			shortTgt: "browser", browName: "Google Chrome", browExe: chrome,
			wantName: "Google Chrome.lnk", wantTarget: chrome, wantIcon: chrome,
		},
		{
			name:     "目标指向浏览器但图标要本程序",
			shortTgt: "browser", shortIcon: "self",
			browName: "Google Chrome", browExe: chrome,
			wantName: "Google Chrome.lnk", wantTarget: chrome, wantIcon: self,
		},
		{
			name:      "自定义名字 + 目标浏览器 + 借用图标",
			shortName: "我的浏览器", shortTgt: "browser", shortIcon: "browser",
			browName: "Quark", browExe: `C:\Users\a\AppData\Local\Programs\Quark\quark.exe`,
			wantName:   "我的浏览器.lnk",
			wantTarget: `C:\Users\a\AppData\Local\Programs\Quark\quark.exe`,
			wantIcon:   `C:\Users\a\AppData\Local\Programs\Quark\quark.exe`,
		},
		{
			name:      "图标填具体文件路径",
			shortName: "快捷", shortIcon: "D:/icons/my.ico",
			wantName: "快捷.lnk", wantTarget: self, wantIcon: "D:/icons/my.ico",
		},
		{
			name:      "要借用浏览器图标但没解析到浏览器：回退本程序",
			shortName: "快捷", shortIcon: "browser",
			wantName: "快捷.lnk", wantTarget: self, wantIcon: self,
		},
		{
			name:      "名字已带 .lnk 不再重复追加",
			shortName: "自定义.lnk", wantName: "自定义.lnk", wantTarget: self, wantIcon: self,
		},
	}

	for _, c := range cases {
		got := planShortcut(c.shortName, c.shortTgt, c.shortIcon, self, c.browName, c.browExe)
		if got.Skip != c.wantSkip {
			t.Errorf("%s: Skip=%v，期望 %v", c.name, got.Skip, c.wantSkip)
			continue
		}
		if c.wantSkip {
			continue
		}
		if got.Name != c.wantName {
			t.Errorf("%s: Name=%q，期望 %q", c.name, got.Name, c.wantName)
		}
		if got.Target != c.wantTarget {
			t.Errorf("%s: Target=%q，期望 %q", c.name, got.Target, c.wantTarget)
		}
		if got.Icon != c.wantIcon {
			t.Errorf("%s: Icon=%q，期望 %q", c.name, got.Icon, c.wantIcon)
		}
	}
}

func TestNeedBrowserResolve(t *testing.T) {
	cases := []struct {
		tgt, icon string
		want      bool
	}{
		{"", "", false},
		{"self", "", false},
		{"browser", "", true},
		{"", "browser", true},
		{"browser", "self", true},
		{"", "self", false},
		{"", "D:/x.ico", false},
		{"Browser", "BROWSER", true},
	}
	for _, c := range cases {
		if got := needBrowserResolve(c.tgt, c.icon); got != c.want {
			t.Errorf("needBrowserResolve(%q,%q)=%v，期望 %v", c.tgt, c.icon, got, c.want)
		}
	}
}

func TestPlanDesktopWrite(t *testing.T) {
	cases := []struct {
		in   string
		want desktopWriteMode
	}{
		{"", desktopAuto}, // 默认：智能单图标，桌面上只出现一个图标
		{"auto", desktopAuto},
		{"  auto  ", desktopAuto},
		{"single", desktopAuto},
		{"不认识的取值", desktopAuto}, // 无法识别时退回默认
		{"both", desktopBoth},
		{"all", desktopBoth},
		{"user", desktopUser},
		{"USER", desktopUser},
		{"current", desktopUser},
		{"public", desktopPublic},
		{"Public", desktopPublic},
		{"common", desktopPublic},
	}
	for _, c := range cases {
		if got := planDesktopWrite(c.in).Mode; got != c.want {
			t.Errorf("planDesktopWrite(%q)=%v，期望 %v", c.in, got, c.want)
		}
	}
}
