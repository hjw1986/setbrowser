// 命令行参数解析。放在无平台限制的文件里，便于在任意系统上跑单元测试。
package main

import "strings"

// parseMode 解析命令行参数，返回执行模式与“静默”标志。
//
//	mode   : redirect（默认）/ boot / restore / apply / watch / uninstall / status / resetfirst / install / auto
//	silent : true 表示只改注册表，不打开浏览器；false 表示改完顺带调起浏览器
//
// 同一类开关后面的值覆盖前面的，例如 `-silent -open` 最终为“打开浏览器”。
func parseMode(args []string) (mode string, silent bool) {
	mode = "redirect"
	for _, a := range args {
		switch strings.ToLower(strings.TrimSpace(a)) {
		case "-redirect":
			mode = "redirect"
		case "-silent", "-quiet", "-background":
			silent = true
		case "-open":
			silent = false
		case "-auto", "-autostart":
			mode = "auto"
		case "-boot", "-startup", "-onboot":
			mode = "boot"
		case "-restore", "-undo":
			mode = "restore"
		case "-apply":
			mode = "apply"
		case "-watch":
			mode = "watch"
		case "-uninstall":
			mode = "uninstall"
		case "-status":
			mode = "status"
		case "-reset-first", "-resetfirst":
			mode = "resetfirst"
		case "-install", "-setup":
			mode = "install"
		case "-shortcut", "-lnk", "-desktop":
			mode = "shortcut"
		case "-clean", "-cleanshortcuts":
			mode = "clean"
		case "-taskbar", "-pin":
			mode = "taskbar"
		}
	}
	return mode, silent
}
