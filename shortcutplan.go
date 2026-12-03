// 桌面快捷方式的“形态规划”：由配置决定文件名、目标、起始位置与图标。
//
// 抽到与平台无关的文件里，便于在任意系统上跑单元测试；真正调用 COM 写 .lnk
// 的部分在 shortcut_windows.go。
package main

import (
	"path/filepath"
	"strings"
)

// defaultShortcutName 是桌面快捷方式的默认文件名（不含 .lnk）。
// 配置里 shortcut_name 可改名，写成 "none" 表示不创建。
const defaultShortcutName = "设为默认浏览器"

// defaultShortcutDesc 是本程序快捷方式的默认备注。
const defaultShortcutDesc = "设置默认浏览器：双击把指定浏览器接管为默认，无需管理员、无需重启"

// shortcutPlan 是桌面快捷方式最终要落成的样式。
type shortcutPlan struct {
	Skip    bool   // true：配置要求跳过创建
	Name    string // 文件名，已带 .lnk
	Target  string // 快捷方式指向的 exe
	WorkDir string // 起始位置
	Icon    string // 图标来源文件；空表示不显式设置
	Desc    string // 备注
}

// planShortcut 依据配置算出快捷方式的各项取值。
//
// 目标：默认指向本程序自己；shortcutTarget=browser 时指向目标浏览器。
// 图标：shortcutIcon 留空时跟随目标（指向谁就用谁的图标）；
//
//	"browser" 用目标浏览器的图标，"self" 用本程序的图标，
//	其它非空值当作图标文件路径（.exe / .dll / .ico），
//	因此可以做到“目标指向本程序、图标借用浏览器”。
func planShortcut(shortcutName, shortcutTarget, shortcutIcon, selfExe, browserName, browserExe string) shortcutPlan {
	p := shortcutPlan{
		Target:  selfExe,
		WorkDir: filepath.Dir(selfExe),
		Desc:    defaultShortcutDesc,
	}

	name := strings.TrimSpace(shortcutName)
	if strings.EqualFold(name, "none") {
		p.Skip = true
		return p
	}
	if name == "" {
		name = defaultShortcutName
	}

	browserExe = strings.TrimSpace(browserExe)
	toBrowser := strings.EqualFold(strings.TrimSpace(shortcutTarget), "browser") && browserExe != ""
	if toBrowser {
		p.Target = browserExe
		p.WorkDir = filepath.Dir(browserExe)
		p.Desc = strings.TrimSpace(browserName)
		if p.Desc == "" {
			p.Desc = defaultShortcutDesc
		}
		// 名字仍是默认名时，改用浏览器名，免得桌面上分不清是哪个浏览器。
		if name == defaultShortcutName {
			if n := strings.TrimSpace(browserName); n != "" {
				name = n
			}
		}
	}

	switch strings.ToLower(strings.TrimSpace(shortcutIcon)) {
	case "":
		// 跟随目标：指向谁就用谁的图标。
		if toBrowser {
			p.Icon = browserExe
		} else {
			p.Icon = selfExe
		}
	case "browser":
		p.Icon = browserExe
		if p.Icon == "" {
			p.Icon = selfExe
		}
	case "self":
		p.Icon = selfExe
	default:
		p.Icon = strings.TrimSpace(shortcutIcon)
	}

	if !strings.HasSuffix(strings.ToLower(name), ".lnk") {
		name += ".lnk"
	}
	p.Name = name
	return p
}

// needBrowserResolve 判断创建快捷方式前要不要先定位浏览器：
// 目标指向浏览器，或图标要借用浏览器图标时，两者都需要先解析出浏览器的 exe。
func needBrowserResolve(shortcutTarget, shortcutIcon string) bool {
	return strings.EqualFold(strings.TrimSpace(shortcutTarget), "browser") ||
		strings.EqualFold(strings.TrimSpace(shortcutIcon), "browser")
}

// desktopWriteMode 描述快捷方式最终要落到哪张桌面。
type desktopWriteMode int

const (
	// desktopAuto：智能单图标（默认）。能写公共桌面就只写公共桌面（所有登录用户
	// 都能看到、且合并显示后只有一个图标），否则退回只写用户桌面；并清掉另一张
	// 桌面上重复的同名快捷方式。
	desktopAuto desktopWriteMode = iota
	// desktopBoth：用户桌面 + 公共桌面各写一份（显式要求时才用，合并显示会有两个图标）。
	desktopBoth
	// desktopUser：只写当前身份的用户桌面。
	desktopUser
	// desktopPublic：只写公共桌面。
	desktopPublic
)

// shortcutDesktopPlan 是“写到哪个桌面”的规划结果。
type shortcutDesktopPlan struct {
	Mode desktopWriteMode
}

// planDesktopWrite 解析配置项 shortcut_desktop。
//
// 取值（大小写、空格不敏感）：
//
//	""/"auto"/"single"    → 智能单图标（默认，最终桌面只有一个图标）
//	"both"/"all"          → 用户桌面 + 公共桌面各写一份
//	"user"/"current"      → 只写用户桌面
//	"public"/"common"     → 只写公共桌面
//	其它无法识别的值       → 按默认 auto 处理
//
// 默认只放一个图标：Windows 桌面是“用户桌面 + 公共桌面”合并显示的，两张桌面都写
// 同名文件时桌面上会出现两个一模一样的图标。
func planDesktopWrite(v string) shortcutDesktopPlan {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "both", "all":
		return shortcutDesktopPlan{Mode: desktopBoth}
	case "user", "current", "self":
		return shortcutDesktopPlan{Mode: desktopUser}
	case "public", "common", "all-users", "allusers":
		return shortcutDesktopPlan{Mode: desktopPublic}
	case "", "auto", "single":
		return shortcutDesktopPlan{Mode: desktopAuto}
	default:
		return shortcutDesktopPlan{Mode: desktopAuto}
	}
}
