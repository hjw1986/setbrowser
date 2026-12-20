//go:build windows

// 任务栏快捷方式的管理：
//  1. 扫描 %APPDATA%\Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar，
//     把指向其他浏览器（或文件名含其他浏览器标识词）的 .lnk / .url 取消固定并删除
//     （删除前同样先备份到 exe 目录下的 _removed_shortcuts）。
//  2. 把本程序（或配置指定的 shortcut_target / shortcut_icon）固定到任务栏：
//     - 优先使用 Windows 10/11 底层的 IPinnedList3::Modify COM 接口（CLSID_TaskbandPin）；
//     - 若系统不支持（如更早的 Windows 7/8/10 版本），退回 Shell.Application 菜单动作；
//     - 若两者均失败，再退回直接将 .lnk 写入 TaskBar 目录。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// taskbarRelativeDir 是 Windows 存放“固定到任务栏”快捷方式的相对路径。
const taskbarRelativeDir = `Microsoft\Internet Explorer\Quick Launch\User Pinned\TaskBar`

// IPinnedList3 COM 相关常量（Windows 10 1809+ / Windows 11 固定与取消固定任务栏）。
var (
	// {90AA3A4E-1CBA-4233-B8BB-535773D48449} CLSID_TaskbandPin
	clsidTaskbandPin = windows.GUID{
		Data1: 0x90AA3A4E, Data2: 0x1CBA, Data3: 0x4233,
		Data4: [8]byte{0xB8, 0xBB, 0x53, 0x57, 0x73, 0xD4, 0x84, 0x49},
	}
	// {0DD79AE2-D156-45D4-9EEB-3B549769E940} IID_IPinnedList3
	iidPinnedList3 = windows.GUID{
		Data1: 0x0DD79AE2, Data2: 0xD156, Data3: 0x45D4,
		Data4: [8]byte{0x9E, 0xEB, 0x3B, 0x54, 0x97, 0x69, 0xE9, 0x40},
	}
	modShell32            = windows.NewLazySystemDLL("shell32.dll")
	procILCreateFromPathW = modShell32.NewProc("ILCreateFromPathW")
	procILFree            = modShell32.NewProc("ILFree")
)

const (
	pinnedList3Modify = 16 // IPinnedList3::Modify（虚表第 17 项，从 0 开始）
	plmcExplorer      = 4  // PLMC_EXPLORER
)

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

// modifyTaskbarPinCOM 调用 IPinnedList3::Modify(unpinPIDL, pinPIDL, PLMC_EXPLORER)。
// pin=true 为固定，pin=false 为取消固定。
func modifyTaskbarPinCOM(lnkPath string, pin bool) error {
	_ = windows.CoInitializeEx(0, coinitApartmentThread)
	defer windows.CoUninitialize()

	var pinnedList unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidTaskbandPin)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidPinnedList3)),
		uintptr(unsafe.Pointer(&pinnedList)),
	)
	if hr != 0 || pinnedList == nil {
		return fmt.Errorf("创建 IPinnedList3 失败 (HRESULT=0x%08X)", uint32(hr))
	}
	defer comRelease(pinnedList)

	p, err := windows.UTF16PtrFromString(lnkPath)
	if err != nil {
		return err
	}
	pidl, _, _ := procILCreateFromPathW.Call(uintptr(unsafe.Pointer(p)))
	if pidl == 0 {
		return fmt.Errorf("ILCreateFromPathW 返回空: %s", lnkPath)
	}
	defer procILFree.Call(pidl)

	var unpinPIDL, pinPIDL uintptr
	if pin {
		pinPIDL = pidl
	} else {
		unpinPIDL = pidl
	}
	hr2, _, _ := syscall.SyscallN(
		comMethod(pinnedList, pinnedList3Modify),
		uintptr(pinnedList),
		unpinPIDL,
		pinPIDL,
		uintptr(plmcExplorer),
	)
	if hr2 != 0 {
		return fmt.Errorf("IPinnedList3::Modify 失败 (HRESULT=0x%08X)", uint32(hr2))
	}
	return nil
}

// psQuote 把字符串安全包进 PowerShell 单引号字面量里。
func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// invokeTaskbarVerb 通过 PowerShell 调用 Shell.Application 的任务栏固定/取消固定动作（旧版系统兜底）。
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
		// 1) 优先用 IPinnedList3::Modify 取消固定；2) 退回 Shell 菜单动作；3) 若文件仍在则备份删除。
		if err := modifyTaskbarPinCOM(full, false); err != nil {
			logf("[任务栏] COM 取消固定未生效 %s（%v），尝试 Shell 菜单动作。", e.Name(), err)
			if vErr := invokeTaskbarVerb(full, false); vErr != nil {
				logf("[任务栏] 取消固定菜单动作未生效 %s（%v），改为直接备份删除文件。", e.Name(), vErr)
			}
		}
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

	lnkArgs := ""
	if strings.EqualFold(strings.TrimSpace(cfg.ShortcutTarget), "browser") {
		lnkArgs = strings.TrimSpace(cfg.ShortcutURL)
	}
	dst := filepath.Join(dir, p.Name)
	// 若已存在，先检查目标是否一致：一致则原地更新属性；
	// 注意：如果只是之前直接写入的文件但未真正注册到 Taskband，依然可以重新走一次 COM 固定。
	if st, err := os.Stat(dst); err == nil && !st.IsDir() && st.Size() > 0 {
		if err := writeShellLinkArgs(dst, p.Target, p.WorkDir, p.Desc, p.Icon, lnkArgs); err != nil {
			return err
		}
		if comErr := modifyTaskbarPinCOM(dst, true); comErr != nil {
			logf("[任务栏] COM 确认固定未生效（%v），已保留现有快捷方式: %s", comErr, dst)
		} else {
			logf("[任务栏] 已更新并固定任务栏快捷方式: %s → %s", dst, p.Target)
		}
		return nil
	}

	// 在临时目录生成同名 .lnk，优先通过 IPinnedList3::Modify 固定；
	// 失败再试 Shell.Application 菜单动作；两者都失败才直接写入 TaskBar 目录。
	tmpDir, err := os.MkdirTemp("", "setbrowser-tb-*")
	if err == nil {
		defer os.RemoveAll(tmpDir)
		tmpLnk := filepath.Join(tmpDir, p.Name)
		if wErr := writeShellLinkArgs(tmpLnk, p.Target, p.WorkDir, p.Desc, p.Icon, lnkArgs); wErr == nil {
			if comErr := modifyTaskbarPinCOM(tmpLnk, true); comErr == nil {
				logf("[任务栏] 已通过 IPinnedList3 固定到任务栏: %s → %s", p.Name, p.Target)
				return nil
			} else {
				logf("[任务栏] IPinnedList3 固定失败（%v），尝试系统菜单动作。", comErr)
			}
			if pinErr := invokeTaskbarVerb(tmpLnk, true); pinErr == nil {
				if st, sErr := os.Stat(dst); sErr == nil && st.Size() > 0 {
					logf("[任务栏] 已通过系统动作固定到任务栏: %s → %s", dst, p.Target)
					return nil
				}
			} else {
				logf("[任务栏] 系统“固定到任务栏”动作不可用（%v），改为写入 TaskBar 目录。", pinErr)
			}
		}
	}

	// 最后兜底：直接写入 User Pinned\TaskBar 目录。
	if err := writeShellLinkArgs(dst, p.Target, p.WorkDir, p.Desc, p.Icon, lnkArgs); err != nil {
		return err
	}
	logf("[任务栏] 已写入任务栏快捷方式（兜底）: %s → %s（图标: %s）", dst, p.Target, p.Icon)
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
