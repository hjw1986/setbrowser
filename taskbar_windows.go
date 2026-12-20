//go:build windows

// 任务栏快捷方式的管理：
//  1. 扫描 %APPDATA%\Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar，
//     把指向其他浏览器（或文件名含其他浏览器标识词）的 .lnk / .url 取消固定并删除
//     （删除前同样先备份到 exe 目录下的 _removed_shortcuts）。
//  2. 把本程序（或配置指定的 shortcut_target / shortcut_icon）固定到任务栏：
//     优先通过 Shell.Application 的“固定到任务栏”菜单动作触发；若系统版本屏蔽了
//     该动作（例如较新的 Windows 10 / 11），则退回直接将 .lnk 写入 TaskBar 目录。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// taskbarRelativeDir 是 Windows 存放“固定到任务栏”快捷方式的相对路径。
const taskbarRelativeDir = `Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar`

// shouldRemoveOtherTaskbarShortcuts 读配置里 remove_other_browser_taskbar_shortcuts；
// 未设置时默认开启（跟随“自动删除其他浏览器快捷方式”的行为）。
func shouldRemoveOtherTaskbarShortcuts(cfg *config) bool {
	if cfg.RemoveTaskbarShortcuts == nil {
		return true
	}
	return *cfg.RemoveTaskbarShortcuts
}

// shouldPinTaskbarShortcut 读配置里 taskbar_pin；未设置时默认开启。
func shouldPinTaskbarShortcut(cfg *config) bool {
	if cfg.TaskbarPin == nil {
		return true
	}
	return *cfg.TaskbarPin
}

// taskbarDir 返回当前用户的“固定到任务栏”快捷方式目录。
func taskbarDir() (string, error) {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_RoamingAppData, windows.KF_FLAG_DEFAULT); err == nil {
		if s := strings.TrimSpace(p); s != "" {
			return filepath.Join(s, taskbarRelativeDir), nil
		}
	}
	if ad := strings.TrimSpace(os.Getenv("APPDATA")); ad != "" {
		return filepath.Join(ad, taskbarRelativeDir), nil
	}
	return "", fmt.Errorf("未找到任务栏固定目录（APPDATA 为空）")
}

// psQuote 把字符串安全包进 PowerShell 单引号字面量里。
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// invokeTaskbarVerb 通过 PowerShell 调用 Shell.Application 的任务栏固定/取消固定动作。
// pin=true 执行“固定到任务栏”，pin=false 执行“从任务栏取消固定”。
func invokeTaskbarVerb(lnkPath string, pin bool) error {
	var cond string
	if pin {
		cond = `$vn -eq 'pin to taskbar' -or $vn -eq 'taskbarpin' -or $vn -eq '固定到任务栏' -or ($vn -like '*任务栏*' -and $vn -like '*固定*' -and $vn -notlike '*取消*') -or ($vn -like '*taskbar*' -and $vn -like '*pin*' -and $vn -notlike '*unpin*')`
	} else {
		cond = `$vn -eq 'unpin from taskbar' -or $vn -eq 'taskbarunpin' -or $vn -eq '从任务栏取消固定' -or $vn -eq '取消固定到任务栏' -or ($vn -like '*任务栏*' -and $vn -like '*取消固定*') -or ($vn -like '*taskbar*' -and $vn -like '*unpin*')`
	}
	script := fmt.Sprintf(
		`$p = %s; `+
			`$d = Split-Path -Parent $p; `+
			`$f = Split-Path -Leaf $p; `+
			`$s = New-Object -ComObject Shell.Application; `+
			`$n = $s.Namespace($d); if (-not $n) { exit 2 }; `+
			`$i = $n.ParseName($f); if (-not $i) { exit 3 }; `+
			`$hit = $false; `+
			`foreach ($v in $i.Verbs()) { `+
			`  $vn = ($v.Name -replace '\(&[A-Za-z0-9]\)','' -replace '&','').Trim().ToLower(); `+
			`  if (%s) { $v.DoIt(); $hit = $true; break } `+
			`}; `+
			`if ($hit) { exit 0 } else { exit 1 }`,
		psQuote(lnkPath),
		cond,
	)
	out, err := runHidden("powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
	if err != nil {
		msg := strings.TrimSpace(out)
		if msg != "" {
			return fmt.Errorf("%v (%s)", err, msg)
		}
		return err
	}
	return nil
}

// cleanOtherBrowserTaskbarShortcuts 扫描任务栏固定目录，取消固定并删除其他浏览器的快捷方式。
func cleanOtherBrowserTaskbarShortcuts(cfg *config, target browserInfo) {
	if !shouldRemoveOtherTaskbarShortcuts(cfg) {
		logf("[任务栏] 配置已关闭任务栏清理（remove_other_browser_taskbar_shortcuts=false）。")
		return
	}
	dir, err := taskbarDir()
	if err != nil {
		logf("[任务栏] %v", err)
		return
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			logf("[任务栏] 目录不存在，跳过清理: %s", dir)
			return
		}
		logf("[任务栏] 读取任务栏目录失败 %s: %v", dir, err)
		return
	}

	j := buildShortcutJudge(cfg, target)
	logf("[任务栏] 扫描任务栏其他浏览器快捷方式（保留本程序 %s、目标浏览器 %q）…",
		strings.Join(j.KeepNames, " / "), target.Name)

	removed := 0
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".lnk" && ext != ".url" {
			continue
		}
		full := filepath.Join(dir, e.Name())
		var targetPath string
		if ext == ".lnk" {
			targetPath = readShellLinkTarget(full)
		} else {
			targetPath = readURLFileTarget(full)
		}
		del, why := j.removeNeeded(e.Name(), targetPath)
		if !del {
			continue
		}
		// 先尝试通过 Shell 取消固定，让资源管理器同步更新 Taskband 缓存。
		if err := invokeTaskbarVerb(full, false); err != nil {
			logf("[任务栏] 取消固定菜单动作未生效 %s（%v），改为直接备份删除文件。", e.Name(), err)
		}
		// 若文件仍在，则备份并删除。
		if _, statErr := os.Stat(full); statErr == nil {
			if rmErr := backupAndRemoveShortcut(full); rmErr != nil {
				logf("[任务栏] 删除 %s 失败: %v", e.Name(), rmErr)
				continue
			}
		}
		logf("[任务栏] 已移除任务栏快捷方式 %s（%s）", e.Name(), why)
		removed++
	}
	if removed == 0 {
		logf("[任务栏] 任务栏上没有需要删除的其他浏览器快捷方式。")
		return
	}
	logf("[任务栏] 共移除 %d 个其他浏览器快捷方式。", removed)
}

// ensureTaskbarShortcutFromConfig 把本程序（或配置目标）固定到任务栏。
func ensureTaskbarShortcutFromConfig(cfg *config, b browserInfo) error {
	if !shouldPinTaskbarShortcut(cfg) {
		logf("[任务栏] 配置已关闭自动固定到任务栏（taskbar_pin=false）。")
		return nil
	}
	p := planShortcut(cfg.ShortcutName, cfg.ShortcutTarget, cfg.ShortcutIcon, exePath, b.Name, b.ExePath)
	if p.Skip {
		logf("[任务栏] 配置 shortcut_name=none，跳过固定到任务栏。")
		return nil
	}

	dir, err := taskbarDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("创建任务栏目录失败 %s: %v", dir, err)
	}

	dst := filepath.Join(dir, p.Name)
	// 若已存在同名或指向同一目标的快捷方式，直接原地更新，避免重复固定。
	if st, err := os.Stat(dst); err == nil && !st.IsDir() && st.Size() > 0 {
		if err := writeShellLink(dst, p.Target, p.WorkDir, p.Desc, p.Icon); err != nil {
			return err
		}
		logf("[任务栏] 已更新任务栏快捷方式: %s → %s", dst, p.Target)
		return nil
	}

	// 先在临时目录生成一个同名 .lnk，再尝试通过 Shell“固定到任务栏”动作固定；
	// 这样可以避开重复文件，并在支持该动作的系统上立刻更新 Taskband。
	tmpDir, err := os.MkdirTemp("", "setbrowser-tb-*")
	if err == nil {
		defer os.RemoveAll(tmpDir)
		tmpLnk := filepath.Join(tmpDir, p.Name)
		if wErr := writeShellLink(tmpLnk, p.Target, p.WorkDir, p.Desc, p.Icon); wErr == nil {
			if pinErr := invokeTaskbarVerb(tmpLnk, true); pinErr == nil {
				// 确认是否已落入任务栏目录。
				if st, sErr := os.Stat(dst); sErr == nil && st.Size() > 0 {
					logf("[任务栏] 已通过系统动作固定到任务栏: %s → %s", dst, p.Target)
					return nil
				}
			} else {
				logf("[任务栏] 系统“固定到任务栏”动作不可用（%v），改为写入 TaskBar 目录。", pinErr)
			}
		}
	}

	// 兜底：直接写入 User Pinned\TaskBar 目录。
	// 注：较新的 Windows 10/11 会限制第三方程序直接调用“固定到任务栏”，
	// 直接写入的 .lnk 在某些系统上需要重启资源管理器或手动固定才能立即显示。
	if err := writeShellLink(dst, p.Target, p.WorkDir, p.Desc, p.Icon); err != nil {
		return err
	}
	logf("[任务栏] 已写入任务栏快捷方式: %s → %s（图标: %s）", dst, p.Target, p.Icon)
	return nil
}

// cleanTaskbarShortcutsFromDisk 供开机看护与各模式复用。
func cleanTaskbarShortcutsFromDisk() {
	cfg, err := loadConfig(filepath.Join(exeDir, "config.json"))
	if err != nil {
		logf("[任务栏] 读取配置失败，跳过清理: %v", err)
		return
	}
	b, err := resolveTarget(cfg)
	if err != nil {
		logf("[任务栏] 未能定位目标浏览器，跳过任务栏清理: %v", err)
		return
	}
	cleanOtherBrowserTaskbarShortcuts(cfg, b)
}

// pinTaskbarFromDisk 供开机看护、快捷方式模式与各模式复用。
func pinTaskbarFromDisk() {
	cfg, err := loadConfig(filepath.Join(exeDir, "config.json"))
	if err != nil {
		logf("[任务栏] 读取配置失败，跳过固定: %v", err)
		return
	}
	var b browserInfo
	if needBrowserResolve(cfg.ShortcutTarget, cfg.ShortcutIcon) {
		if bb, err := resolveTarget(cfg); err == nil {
			b = bb
		} else {
			logf("[任务栏] 未能定位目标浏览器（%v），改用本程序的目标与图标。", err)
		}
	}
	if err := ensureTaskbarShortcutFromConfig(cfg, b); err != nil {
		logf("[任务栏] 固定失败: %v", err)
	}
}

// doTaskbar 是 -taskbar 模式：只清理任务栏里的其他浏览器快捷方式，并把自身加上。
func doTaskbar() {
	logf("=== setbrowser taskbar 运行于 %s ===", time.Now().Format("2006-01-02 15:04:05"))
	logf("程序: %s", exePath)
	cleanTaskbarShortcutsFromDisk()
	pinTaskbarFromDisk()
	logf("完成：任务栏快捷方式已处理。")
}
