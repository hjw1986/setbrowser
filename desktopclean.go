// 桌面“其他浏览器快捷方式”清理的判定逻辑。
//
// 抽到与平台无关的文件里，便于在任意系统上跑单元测试；真正枚举桌面目录、
// 解析 .lnk 目标的部分在 desktopclean_windows.go。
package main

import (
	"strings"
)

// browserNameTokens 是常见浏览器的中英文标识词，用于按文件名判断某个桌面
// 快捷方式是不是浏览器。这里刻意不收“浏览器”这类泛词，否则会把本程序自己
// 创建的“设为默认浏览器”快捷方式也当成浏览器删掉。
var browserNameTokens = []string{
	"microsoft edge", "msedge", "edge",
	"google chrome", "chrome",
	"firefox", "mozilla",
	"internet explorer", "iexplore",
	"quark", "夸克",
	"360安全", "360极速", "360se", "360chrome",
	"sogou", "搜狗",
	"liebao", "猎豹",
	"maxthon", "遨游",
	"theworld", "世界之窗",
	"qq浏览器", "qqbrowser",
	"uc浏览器", "ucweb",
	"yandex", "opera", "brave", "vivaldi", "centbrowser",
}

// shortcutJudge 汇总“某个桌面快捷方式要不要删”所需的判断信息。
type shortcutJudge struct {
	SelfExe    string   // 本程序 exe 全路径，指向它的快捷方式保留
	KeepNames  []string // 本程序自己创建的快捷方式名（不含扩展名），一律保留
	KeepExe    string   // 目标浏览器 exe 全路径，指向它的快捷方式保留
	KeepTokens []string // 目标浏览器的标识词（小写），命中即视为目标浏览器
	OtherExes  []string // 其他浏览器的 exe 全路径（小写）
	OtherProcs []string // 其他浏览器的进程名（小写，如 chrome.exe）
}

// removeNeeded 判断文件名与目标路径对应的桌面快捷方式是否应当删除，
// 第二个返回值给出原因，仅用于写日志。
func (j shortcutJudge) removeNeeded(fileName, target string) (bool, string) {
	nameNoExt := strings.ToLower(winNoExt(fileName))
	targetLower := strings.ToLower(strings.TrimSpace(target))
	targetBase := strings.ToLower(winBase(targetLower))

	// 1. 本程序自己创建的快捷方式：文件名命中保留名单，或目标指向本程序，都保留。
	for _, n := range j.KeepNames {
		if n != "" && nameNoExt == strings.ToLower(strings.TrimSpace(n)) {
			return false, "本程序的快捷方式"
		}
	}
	if j.SelfExe != "" && targetLower != "" && samePath(targetLower, j.SelfExe) {
		return false, "本程序的快捷方式"
	}

	// 2. 目标浏览器自身的快捷方式。
	if j.KeepExe != "" && targetLower != "" && samePath(targetLower, j.KeepExe) {
		return false, "目标浏览器自身的快捷方式"
	}
	if hit, tok := containsAnyToken(nameNoExt, j.KeepTokens); hit {
		return false, "目标浏览器自身的快捷方式（" + tok + "）"
	}

	// 3. 指向其他浏览器 exe 的快捷方式。
	for _, p := range j.OtherProcs {
		if p != "" && targetBase == p {
			return true, "指向其他浏览器 " + targetBase
		}
	}
	for _, e := range j.OtherExes {
		if e != "" && targetLower != "" && samePath(targetLower, e) {
			return true, "指向其他浏览器 " + winBase(e)
		}
	}

	// 4. 文件名里带其他浏览器的标识词。
	if hit, tok := containsAnyToken(nameNoExt, browserNameTokens); hit {
		return true, "文件名含其他浏览器标识词（" + tok + "）"
	}

	return false, ""
}

// targetShortcutHit 判断桌面上的某个快捷方式是不是“目标浏览器自己的”，
// 需要在创建本程序快捷方式之前先把它替换掉——避免桌面上并存两个“谷歌浏览器”。
//
// 命中任一即算：文件名与本程序要用的快捷方式名相同；目标指向目标浏览器的 exe；
// 或文件名命中目标浏览器标识词（用 keepTokens，不含“浏览器”这类泛词）。
// 返回命中与否以及原因（仅用于写日志）。
func targetShortcutHit(fileName, target, ourName string, keepTokens []string, keepExe string) (bool, string) {
	base := strings.ToLower(winNoExt(fileName))
	if base != "" {
		if our := strings.ToLower(winNoExt(ourName)); our != "" && base == our {
			return true, "与本程序快捷方式同名"
		}
	}
	tl := strings.ToLower(strings.TrimSpace(target))
	if keepExe != "" && tl != "" && samePath(tl, keepExe) {
		return true, "指向目标浏览器 " + winBase(keepExe)
	}
	if hit, tok := containsAnyToken(base, keepTokens); hit {
		return true, "文件名是目标浏览器（" + tok + "）"
	}
	return false, ""
}

// containsAnyToken 判断 s 是否包含 tokens 里的任一词，返回命中的那个。
func containsAnyToken(s string, tokens []string) (bool, string) {
	for _, t := range tokens {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && strings.Contains(s, t) {
			return true, t
		}
	}
	return false, ""
}

// winBase 取 Windows 路径的最后一段（同时兼容 / 与 \），不依赖当前运行平台。
// 用 filepath.Base 在非 Windows 系统上会把整条 Windows 路径当成一个名字。
func winBase(p string) string {
	p = strings.TrimSpace(p)
	p = strings.ReplaceAll(p, "/", `\`)
	if i := strings.LastIndex(p, `\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// winExt 取 Windows 路径的扩展名（含点）；没有扩展名时返回空串。
func winExt(p string) string {
	b := winBase(p)
	if i := strings.LastIndex(b, "."); i >= 0 {
		return b[i:]
	}
	return ""
}

// winNoExt 取 Windows 路径去掉扩展名后的文件名。
func winNoExt(p string) string {
	b := winBase(p)
	if i := strings.LastIndex(b, "."); i > 0 {
		return b[:i]
	}
	return b
}

// samePath 比较两个 Windows 路径：展开 %VAR%、把 / 统一成 \、忽略大小写与尾部斜杠。
func samePath(a, b string) bool {
	na := strings.TrimRight(normalizeWinPath(a), `\`)
	nb := strings.TrimRight(normalizeWinPath(b), `\`)
	return na != "" && nb != "" && strings.EqualFold(na, nb)
}
