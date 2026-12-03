// “同一相对路径、盘符不同”的定点重试。
//
// 连锁分店 / 网吧常见：各机器的浏览器目录名完全一样，只是放在不同盘符上，例如
// 这家是 G:\通用工具\谷歌浏览器\win10\chrome.exe，那家是 Y:\通用工具\谷歌浏览器\win10\chrome.exe。
// 这种情况不必全盘扫描：把配置里的路径剥掉盘符，拿剩下的相对路径去各个盘符上试一遍即可命中，
// 快得多（几百次 Stat 而不是遍历整盘）。
//
// 该文件与平台无关，便于在任意系统上跑单元测试；盘符列表由 drives_windows.go 提供。
package main

import "strings"

// splitDriveLetter 拆出 Windows 路径的盘符与剩余部分。
//
//	"G:\通用工具\chrome.exe" → ("G", "\通用工具\chrome.exe", true)
//	"y:\a\b.exe"             → ("Y", "\a\b.exe", true)
//	"Y:"                     → ("Y", "\", true)
//	"\\server\share\a.exe"   → ("", 原样, false)   UNC 路径没有盘符
//	"Chrome\chrome.exe"      → ("", 原样, false)   相对路径没有盘符
//
// 只有“单个字母 + 冒号”开头才认定为盘符，避免把 "http:" 之类误判。
func splitDriveLetter(p string) (letter, rest string, ok bool) {
	s := strings.TrimSpace(strings.Trim(strings.TrimSpace(p), `"'`))
	if len(s) < 2 || s[1] != ':' {
		return "", s, false
	}
	c := s[0]
	if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
		return "", s, false
	}
	rest = s[2:]
	if rest == "" {
		rest = `\`
	} else if rest[0] != '\\' && rest[0] != '/' {
		rest = `\` + rest
	}
	return strings.ToUpper(string(c)), rest, true
}

// driveLetterOf 从 "Y:"、"Y:\"、"Y:\\dir"、"Y" 这类写法里取出大写盘符字母，认不出返回空串。
func driveLetterOf(s string) string {
	if l, _, ok := splitDriveLetter(s); ok {
		return l
	}
	t := strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"'`))
	if len(t) == 1 {
		c := t[0]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			return strings.ToUpper(t)
		}
	}
	return ""
}

// retryPathOnOtherDrives 把 candidate 剥掉盘符后，拿相同的相对路径到 drives 里的其它盘符上逐个尝试。
// exists 由调用方注入（Windows 下是“文件确实存在”的判断），便于测试。
//
// 返回：命中的完整路径、尝试过的路径列表、是否命中。
// candidate 本身所在的盘会被跳过（它已经试过了，本来就不存在）。
func retryPathOnOtherDrives(candidate string, drives []string, exists func(string) bool) (string, []string, bool) {
	orig, rest, ok := splitDriveLetter(candidate)
	if !ok || strings.TrimSpace(rest) == "" {
		return "", nil, false
	}
	seen := map[string]bool{orig: true}
	var tried []string
	for _, d := range drives {
		letter := driveLetterOf(d)
		if letter == "" || seen[letter] {
			continue
		}
		seen[letter] = true
		p := letter + ":" + rest
		tried = append(tried, p)
		if exists(p) {
			return p, tried, true
		}
	}
	return "", tried, false
}
