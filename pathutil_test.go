package main

import "testing"

func TestNormalizeWinPath(t *testing.T) {
	cases := []struct{ in, want string }{
		{"C:/Tools/My Browser/Quark/quark.exe", `C:\Tools\My Browser\Quark\quark.exe`},
		{`  "E:/a/b.exe"  `, `E:\a\b.exe`},
		{"F:/绿版/浏览器/Quark.exe", `F:\绿版\浏览器\Quark.exe`},
		{`D:\Green\Quark\Quark.exe`, `D:\Green\Quark\Quark.exe`},
	}
	for _, c := range cases {
		if got := normalizeWinPath(c.in); got != c.want {
			t.Errorf("normalizeWinPath(%q) = %q, 期望 %q", c.in, got, c.want)
		}
	}
}

func TestExpandWinEnv(t *testing.T) {
	t.Setenv("WINBROWSERTEST", `X:\dir`)
	if got := expandWinEnv(`%WINBROWSERTEST%/a.exe`); got != `X:\dir/a.exe` {
		t.Errorf("展开失败: %q", got)
	}
	// 不存在的变量原样保留。
	if got := expandWinEnv(`%NO_SUCH_VAR_XYZ%/b.exe`); got != `%NO_SUCH_VAR_XYZ%/b.exe` {
		t.Errorf("未知变量应原样保留: %q", got)
	}
}
