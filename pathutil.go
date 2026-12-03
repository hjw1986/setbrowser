// 路径与环境变量处理。放在无平台限制的文件里，便于在任意系统上跑单元测试。
package main

import (
	"os"
	"regexp"
	"strings"
)

var reWinEnv = regexp.MustCompile(`%([^%\r\n]+)%`)

// expandWinEnv 展开 Windows 风格的 %VAR% 环境变量；取不到就原样保留。
// 兼容 %ProgramFiles(x86)% 这类带括号的名字。
func expandWinEnv(s string) string {
	return reWinEnv.ReplaceAllStringFunc(s, func(m string) string {
		name := m[1 : len(m)-1]
		if v, ok := os.LookupEnv(name); ok && v != "" {
			return v
		}
		return m
	})
}

// normalizeWinPath 把用户写法规整为 Windows 路径：去掉两端引号、展开 %VAR%、
// 把 / 换成 \。这样配置里可以直接写正斜杠，避开 JSON 反斜杠转义问题。
func normalizeWinPath(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"'`)
	s = expandWinEnv(s)
	s = strings.ReplaceAll(s, "/", `\`)
	return s
}
