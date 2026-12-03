// 桌面快捷方式清理判定的单元测试：区分本程序快捷方式、目标浏览器快捷方式、
// 其他浏览器快捷方式与无关快捷方式。
package main

import "testing"

func TestRemoveNeeded(t *testing.T) {
	j := shortcutJudge{
		SelfExe:    `C:\tools\setbrowser\setbrowser.exe`,
		KeepNames:  []string{"设为默认浏览器"},
		KeepExe:    `C:\Users\Administrator\AppData\Local\Programs\Quark\quark.exe`,
		KeepTokens: []string{"夸克浏览器", "quark", "夸克", "quark.exe"},
		OtherExes: []string{
			`c:\program files\google\chrome\application\chrome.exe`,
			`c:\program files (x86)\microsoft\edge\application\msedge.exe`,
		},
		OtherProcs: []string{"chrome.exe", "msedge.exe", "firefox.exe", "browser.exe", "uc.exe"},
	}
	cases := []struct {
		name, file, target string
		want               bool
	}{
		{"本程序快捷方式：按名字命中", "设为默认浏览器.lnk", `C:\tools\setbrowser\setbrowser.exe`, false},
		{"本程序快捷方式：按目标命中", "随便起个名.lnk", `C:\tools\setbrowser\setbrowser.exe`, false},
		{"本程序快捷方式：按名字命中（无目标）", "设为默认浏览器.lnk", "", false},
		{"目标浏览器：按目标命中", "夸克浏览器.lnk", `C:\Users\Administrator\AppData\Local\Programs\Quark\quark.exe`, false},
		{"目标浏览器：按短名命中", "夸克.lnk", "", false},
		{"其他浏览器：目标指向 chrome.exe", "Google Chrome.lnk", `C:\Program Files\Google\Chrome\Application\chrome.exe`, true},
		{"其他浏览器：目标指向 msedge.exe", "Microsoft Edge.lnk", `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`, true},
		{"其他浏览器：.url 按名字命中", "Microsoft Edge.url", "", true},
		{"其他浏览器：进程名命中", "浏览器A.lnk", `C:\x\msedge.exe`, true},
		{"其他浏览器：Yandex 进程命中", "Yandex.lnk", `C:\y\browser.exe`, true},
		{"无关：文档快捷方式", "我的文档.lnk", `C:\Users\me\Documents`, false},
		{"无关：空目标且名字无关", "腾讯会议.lnk", "", false},
		{"无关：本程序目录里的图标快捷方式", "设为默认浏览器 - 副本.lnk", "", false},
	}
	for _, c := range cases {
		got, _ := j.removeNeeded(c.file, c.target)
		if got != c.want {
			t.Errorf("%s: removeNeeded(%q, %q) = %v, want %v", c.name, c.file, c.target, got, c.want)
		}
	}
}

func TestSamePath(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{`C:\A\b.exe`, `c:/a/B.EXE`, true},
		{`C:\A\b.exe`, `C:\A\c.exe`, false},
		{`"C:\A\b.exe"`, `C:\A\b.exe`, true},
		{"", `C:\A\b.exe`, false},
		{`C:\A\`, `C:\A`, true},
		{`%ProgramFiles%\A\b.exe`, `C:\Program Files\A\b.exe`, false}, // 测试机无该变量，原样保留 → 不相等
	}
	for _, c := range cases {
		if got := samePath(c.a, c.b); got != c.want {
			t.Errorf("samePath(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestContainsAnyToken(t *testing.T) {
	toks := []string{"夸克", "quark", "Chrome"}
	cases := []struct {
		s     string
		want  bool
		which string
	}{
		{"夸克浏览器", true, "夸克"},
		{"google chrome", true, "chrome"},
		{"quarkbrowser", true, "quark"},
		{"腾讯会议", false, ""},
	}
	for _, c := range cases {
		got, which := containsAnyToken(c.s, toks)
		if got != c.want {
			t.Errorf("containsAnyToken(%q) = %v(%q), want %v", c.s, got, which, c.want)
		}
	}
}
