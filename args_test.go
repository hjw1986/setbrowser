// 参数解析的单元测试：确认“双击打开浏览器 / 开机静默”两种场景取到正确的开关。
package main

import "testing"

func TestParseMode(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantMode   string
		wantSilent bool
	}{
		{"双击无参数：改完顺带打开浏览器", nil, "redirect", false},
		{"-silent：只改注册表不打开浏览器", []string{"-silent"}, "redirect", true},
		{"-quiet：同理静默", []string{"-quiet"}, "redirect", true},
		{"-background：同理静默", []string{"-background"}, "redirect", true},
		{"-boot：开机一次性模式（接管+清理后退出）", []string{"-boot"}, "boot", false},
		{"-startup 与 -onboot 同义", []string{"-startup"}, "boot", false},
		{"先静默后显式打开，以打开为准", []string{"-silent", "-open"}, "redirect", false},
		{"先打开后静默，以静默为准", []string{"-open", "-silent"}, "redirect", true},
		{"-auto：登记开机静默自启", []string{"-auto"}, "auto", false},
		{"大小写与空格不敏感", []string{" -BOOT ", " -Silent "}, "boot", true},
		{"-status 只查看", []string{"-status"}, "status", false},
		{"-restore 撤销", []string{"-restore"}, "restore", false},
		{"-install 走老的系统默认", []string{"-install"}, "install", false},
		{"-shortcut 只创建桌面快捷方式", []string{"-shortcut"}, "shortcut", false},
		{"-lnk 同义，且大小写不敏感", []string{" -LNK "}, "shortcut", false},
		{"-clean 只清理桌面其他浏览器快捷方式", []string{"-clean"}, "clean", false},
		{"-taskbar 清理任务栏并固定自身", []string{"-taskbar"}, "taskbar", false},
		{"-pin 同义", []string{" -PIN "}, "taskbar", false},
	}
	for _, c := range cases {
		gotMode, gotSilent := parseMode(c.args)
		if gotMode != c.wantMode || gotSilent != c.wantSilent {
			t.Errorf("%s: parseMode(%q) = (%q, %v)，期望 (%q, %v)",
				c.name, c.args, gotMode, gotSilent, c.wantMode, c.wantSilent)
		}
	}
}
