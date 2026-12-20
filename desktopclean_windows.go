//go:build windows

// 桌面“其他浏览器快捷方式”的清理：扫描用户桌面与公共桌面，把指向其他浏览器
// （或文件名就是其他浏览器）的 .lnk / .url 删掉，只保留目标浏览器与本程序自己
// 创建的快捷方式。删除前先把原文件备份到 exe 目录下的 _removed_shortcuts。
//
// 该动作只在开机看护（-watch，用 -auto 登记）运行时执行一次；双击运行不清理。
package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const removedShortcutDirName = "_removed_shortcuts"

// IShellLinkW / IPersistFile 的虚表下标与标志位（与 shortcut_windows.go 里的常量配套）。
const (
	shellLinkGetPath = 3 // IShellLinkW::GetPath
	persistFileLoad  = 5 // IPersistFile::Load
	slgpRawPath      = 4 // SLGP_RAWPATH
)

// shouldRemoveOtherShortcuts 读配置里 remove_other_browser_shortcuts；
// 未设置时默认开启（用户明确要“开机自动删除桌面其他浏览器快捷方式”）。
func shouldRemoveOtherShortcuts(cfg *config) bool {
	if cfg.RemoveShortcuts == nil {
		return true
	}
	return *cfg.RemoveShortcuts
}

// readShellLinkTarget 用 IShellLinkW + IPersistFile 读出 .lnk 指向的目标路径。
// 读不到（文件损坏、不是快捷方式）时返回空串。
func readShellLinkTarget(lnkPath string) string {
	_ = windows.CoInitializeEx(0, coinitApartmentThread)
	defer windows.CoUninitialize()

	var shellLink unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidShellLinkW)),
		uintptr(unsafe.Pointer(&shellLink)),
	)
	if hr != 0 || shellLink == nil {
		return ""
	}
	defer comRelease(shellLink)

	var persist unsafe.Pointer
	syscall.SyscallN(comMethod(shellLink, iunknownQueryInterface),
		uintptr(shellLink),
		uintptr(unsafe.Pointer(&iidPersistFile)),
		uintptr(unsafe.Pointer(&persist)))
	if persist == nil {
		return ""
	}
	defer comRelease(persist)

	p, err := windows.UTF16PtrFromString(lnkPath)
	if err != nil {
		return ""
	}
	// Load(pszFileName, STGM_READ=0)
	if hr2, _, _ := syscall.SyscallN(comMethod(persist, persistFileLoad),
		uintptr(persist), uintptr(unsafe.Pointer(p)), 0); hr2 != 0 {
		return ""
	}

	buf := make([]uint16, 2048)
	hr3, _, _ := syscall.SyscallN(comMethod(shellLink, shellLinkGetPath),
		uintptr(shellLink),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0,
		uintptr(slgpRawPath))
	if hr3 != 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buf))
}

// readURLFileTarget 解析 .url（Internet 快捷方式）文本，优先返回 IconFile，
// 否则返回 URL。拿到目标是为了判断它是不是指向某个浏览器。
func readURLFileTarget(urlPath string) string {
	data, err := os.ReadFile(urlPath)
	if err != nil {
		return ""
	}
	var icon, url string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		i := strings.IndexByte(line, '=')
		if i <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:i]))
		val := strings.TrimSpace(line[i+1:])
		switch key {
		case "iconfile":
			if icon == "" {
				icon = val
			}
		case "url":
			if url == "" {
				url = val
			}
		}
	}
	if icon != "" {
		return icon
	}
	return url
}

// desktopDirs 返回要扫描的桌面目录：当前用户桌面 + 公共桌面（去重）。
func desktopDirs() []string {
	var dirs []string
	if d, err := desktopDir(); err == nil && strings.TrimSpace(d) != "" {
		dirs = append(dirs, d)
	}
	if p := strings.TrimSpace(os.Getenv("PUBLIC")); p != "" {
		d := filepath.Join(p, "Desktop")
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			dup := false
			for _, x := range dirs {
				if samePath(x, d) {
					dup = true
					break
				}
			}
			if !dup {
				dirs = append(dirs, d)
			}
		}
	}
	return dirs
}

// buildKeepTokens 汇总“目标浏览器”的标识词，命中这些词的文件名一律保留。
func buildKeepTokens(cfg *config, target browserInfo) []string {
	var toks []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		toks = append(toks, s)
	}
	add(cfg.DisplayName)
	add(target.Name)
	add(target.ValueName)
	add(target.ProcessName)
	add(winNoExt(target.ExePath))
	// 中文名 → 英文关键词的映射里，把命中的中文短词（如“夸克”）一起收进来，
	// 这样桌面上的“夸克.lnk”也能被认作目标浏览器而保留。
	for _, a := range nameAliases {
		if strings.Contains(strings.ToLower(cfg.DisplayName), a.contains) {
			add(a.contains)
			for _, k := range a.keywords {
				add(k)
			}
		}
	}
	return toks
}

// buildShortcutJudge 组装判断所需的信息，其他浏览器的 exe / 进程名来自系统注册。
func buildShortcutJudge(cfg *config, target browserInfo) shortcutJudge {
	j := shortcutJudge{
		SelfExe:    exePath,
		KeepExe:    target.ExePath,
		KeepTokens: buildKeepTokens(cfg, target),
	}
	// 本程序自己创建的快捷方式名一律列入保留名单：默认名、配置名，以及
	// shortcut_target=browser 时实际会用的浏览器名，确保它不会被当成“其他浏览器”删掉。
	addKeepName := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || strings.EqualFold(s, "none") {
			return
		}
		for _, x := range j.KeepNames {
			if strings.EqualFold(x, s) {
				return
			}
		}
		j.KeepNames = append(j.KeepNames, s)
	}
	addKeepName(defaultShortcutName)
	addKeepName(cfg.ShortcutName)
	if strings.EqualFold(strings.TrimSpace(cfg.ShortcutTarget), "browser") {
		addKeepName(target.Name)
	}
	for _, b := range discoverBrowsers() {
		if b.ExePath != "" && samePath(b.ExePath, target.ExePath) {
			continue
		}
		if b.ProcessName != "" && strings.EqualFold(b.ProcessName, target.ProcessName) {
			continue
		}
		if b.ExePath != "" {
			j.OtherExes = append(j.OtherExes, strings.ToLower(normalizeWinPath(b.ExePath)))
		}
		if b.ProcessName != "" {
			j.OtherProcs = append(j.OtherProcs, strings.ToLower(strings.TrimSpace(b.ProcessName)))
		}
	}
	return j
}

// backupAndRemoveShortcut 先把快捷方式复制到备份目录，再删除。
// 备份失败也继续删除，只记日志。
func backupAndRemoveShortcut(path string) error {
	dir := filepath.Join(exeDir, removedShortcutDirName)
	if err := os.MkdirAll(dir, 0755); err == nil {
		dst := filepath.Join(dir, time.Now().Format("20060102-150405")+"_"+filepath.Base(path))
		if err := copyFile(path, dst); err != nil {
			logf("[清理] 备份 %s 失败（仍继续删除）: %v", filepath.Base(path), err)
		}
	} else {
		logf("[清理] 创建备份目录失败（仍继续删除）: %v", err)
	}
	return os.Remove(path)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

// cleanOtherBrowserShortcuts 扫描桌面，删除其他浏览器的快捷方式。
func cleanOtherBrowserShortcuts(cfg *config, target browserInfo) {
	if !shouldRemoveOtherShortcuts(cfg) {
		logf("[清理] 配置已关闭桌面快捷方式清理（remove_other_browser_shortcuts=false）。")
		return
	}
	j := buildShortcutJudge(cfg, target)
	logf("[清理] 开机清理：扫描桌面其他浏览器快捷方式（保留本程序快捷方式 %s、目标浏览器 %q）…",
		strings.Join(j.KeepNames, " / "), target.Name)

	removed := 0
	for _, dir := range desktopDirs() {
		ents, err := os.ReadDir(dir)
		if err != nil {
			logf("[清理] 读取桌面目录失败 %s: %v", dir, err)
			continue
		}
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
			if err := backupAndRemoveShortcut(full); err != nil {
				logf("[清理] 删除 %s 失败: %v", e.Name(), err)
				continue
			}
			logf("[清理] 已删除桌面快捷方式 %s（%s）", e.Name(), why)
			removed++
		}
	}
	if removed == 0 {
		logf("[清理] 桌面上没有需要删除的其他浏览器快捷方式。")
		return
	}
	logf("[清理] 共删除 %d 个其他浏览器快捷方式，原文件已备份到 %s。",
		removed, filepath.Join(exeDir, removedShortcutDirName))
}

// cleanShortcutsFromDisk 供开机看护与各模式复用：读配置、定位浏览器后清理。
func cleanShortcutsFromDisk() {
	cfg, err := loadConfig(filepath.Join(exeDir, "config.json"))
	if err != nil {
		logf("[清理] 读取配置失败，跳过: %v", err)
		return
	}
	b, err := resolveTarget(cfg)
	if err != nil {
		logf("[清理] 未能定位目标浏览器，跳过: %v", err)
		return
	}
	cleanOtherBrowserShortcuts(cfg, b)
}

// doClean 是 -clean 模式：只清理桌面其他浏览器快捷方式，不改注册表。
func doClean() {
	logf("=== setbrowser clean 运行于 %s ===", time.Now().Format("2006-01-02 15:04:05"))
	logf("程序: %s", exePath)
	cleanShortcutsFromDisk()
	cleanTaskbarShortcutsFromDisk()
	logf("完成：桌面与任务栏其他浏览器快捷方式清理已执行。")
}
