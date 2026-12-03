// 打开命令的拼装逻辑。放在无平台限制的文件里，便于在任意系统上跑单元测试。
package main

import (
	"fmt"
	"strings"
)

// buildOpenCommand 拼出某 ProgId 的 shell\open\command 命令行：
// 先打开 home（首页），再打开 link。link 传 "%1" 表示保留被点的原链接；
// home 为空则只打开 link。
//
// 例：exe=`C:\q\quark.exe`，home=`https://www.baidu.com`，link=`%1`
//
//	-> `"C:\q\quark.exe" "https://www.baidu.com" "%1"`
func buildOpenCommand(exe, home, link string) string {
	parts := []string{fmt.Sprintf(`"%s"`, exe)}
	if strings.TrimSpace(home) != "" {
		parts = append(parts, fmt.Sprintf(`"%s"`, strings.TrimSpace(home)))
	}
	if strings.TrimSpace(link) != "" {
		parts = append(parts, fmt.Sprintf(`"%s"`, strings.TrimSpace(link)))
	}
	return strings.Join(parts, " ")
}

// buildLauncherCommand 生成“转交给本程序”的命令行：
//
//	"<self>" --open "%1"
//
// 系统打开网页链接时执行它，由本程序在 --open 模式下分两次调起浏览器
// （先首页、后链接），因此不依赖浏览器对“一次传入多个网址”的处理方式。
func buildLauncherCommand(self string) string {
	return fmt.Sprintf(`"%s" --open "%%1"`, strings.TrimSpace(self))
}

// normalizeHomeMode 归一化首页打开频率配置：
//
//	always —— 每次打开链接都先打开首页；
//	其余（含空值）—— 按 once 处理。
func normalizeHomeMode(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "always", "every", "each":
		return "always"
	default:
		return "once"
	}
}

// shouldOpenHome 判断本次调用是否要打开首页：
//
//	home 为空 —— 不打开；
//	mode=always —— 总是打开；
//	mode=once（默认）—— 仅当浏览器尚未运行时打开一次，
//	已在运行则只打开被点的链接，避免“每点一次链接就多堆一个首页标签”。
func shouldOpenHome(home, mode string, browserRunning bool) bool {
	if strings.TrimSpace(home) == "" {
		return false
	}
	if normalizeHomeMode(mode) == "always" {
		return true
	}
	return !browserRunning
}
