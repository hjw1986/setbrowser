//go:build windows

// 桌面快捷方式的创建。
//
// 这里不引入任何第三方库，直接调用系统自带的 COM 接口：
//
//	CoCreateInstance(CLSID_ShellLink) -> IShellLinkW -> SetPath / SetDescription /
//	SetWorkingDirectory / SetIconLocation -> QueryInterface(IPersistFile) -> Save。
//
// 生成的 .lnk 与“右键 → 新建 → 快捷方式”得到的完全一致。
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

// COM 相关的固定标识。
var (
	// {00021401-0000-0000-C000-000000000046}
	clsidShellLink = windows.GUID{Data1: 0x00021401, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	// {000214F9-0000-0000-C000-000000000046}
	iidShellLinkW = windows.GUID{Data1: 0x000214F9, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	// {0000010B-0000-0000-C000-000000000046}
	iidPersistFile = windows.GUID{Data1: 0x0000010B, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
)

const (
	clsctxInprocServer     = 0x1 // CLSCTX_INPROC_SERVER
	coinitApartmentThread  = 0x2 // COINIT_APARTMENTTHREADED
	shellLinkSetPath       = 20  // IShellLinkW::SetPath
	shellLinkSetDesc       = 7   // IShellLinkW::SetDescription
	shellLinkSetWorkingDir = 9   // IShellLinkW::SetWorkingDirectory
	shellLinkSetArgs       = 11  // IShellLinkW::SetArguments
	shellLinkSetIcon       = 17  // IShellLinkW::SetIconLocation
	persistFileSave        = 6   // IPersistFile::Save
	iunknownQueryInterface = 0   // IUnknown::QueryInterface
	iunknownRelease        = 2   // IUnknown::Release
)

var (
	modOle32             = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInstance = modOle32.NewProc("CoCreateInstance")
)

// comMethod 取 COM 接口虚表里第 index 个方法的函数地址。
func comMethod(iface unsafe.Pointer, index int) uintptr {
	vtbl := *(*unsafe.Pointer)(iface)
	slot := unsafe.Add(vtbl, uintptr(index)*unsafe.Sizeof(uintptr(0)))
	return *(*uintptr)(slot)
}

// comRelease 调用 IUnknown::Release 释放接口。
func comRelease(iface unsafe.Pointer) {
	if iface == nil {
		return
	}
	syscall.SyscallN(comMethod(iface, iunknownRelease), uintptr(iface))
}

// desktopDir 返回当前用户的桌面目录，优先用系统的“已知文件夹”接口。
func desktopDir() (string, error) {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, windows.KF_FLAG_DEFAULT); err == nil {
		if s := strings.TrimSpace(p); s != "" {
			return s, nil
		}
	}
	if up := strings.TrimSpace(os.Getenv("USERPROFILE")); up != "" {
		d := filepath.Join(up, "Desktop")
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d, nil
		}
	}
	return "", fmt.Errorf("未找到桌面目录")
}

// writeShellLink 用 IShellLinkW + IPersistFile 写一个 .lnk 文件（不带启动参数）。
func writeShellLink(lnkPath, target, workDir, desc, icon string) error {
	return writeShellLinkArgs(lnkPath, target, workDir, desc, icon, "")
}

// writeShellLinkArgs 用 IShellLinkW + IPersistFile 写一个可带启动参数的 .lnk 文件。
func writeShellLinkArgs(lnkPath, target, workDir, desc, icon, args string) error {
	// COM 初始化：已初始化过会返回 S_FALSE，这里忽略即可。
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
		return fmt.Errorf("创建 ShellLink 对象失败 (HRESULT=0x%08X)", uint32(hr))
	}
	defer comRelease(shellLink)

	if target != "" {
		p, err := windows.UTF16PtrFromString(target)
		if err != nil {
			return err
		}
		syscall.SyscallN(comMethod(shellLink, shellLinkSetPath),
			uintptr(shellLink), uintptr(unsafe.Pointer(p)))
	}
	if workDir != "" {
		if p, err := windows.UTF16PtrFromString(workDir); err == nil {
			syscall.SyscallN(comMethod(shellLink, shellLinkSetWorkingDir),
				uintptr(shellLink), uintptr(unsafe.Pointer(p)))
		}
	}
	if desc != "" {
		if p, err := windows.UTF16PtrFromString(desc); err == nil {
			syscall.SyscallN(comMethod(shellLink, shellLinkSetDesc),
				uintptr(shellLink), uintptr(unsafe.Pointer(p)))
		}
	}
	if args != "" {
		if p, err := windows.UTF16PtrFromString(args); err == nil {
			syscall.SyscallN(comMethod(shellLink, shellLinkSetArgs),
				uintptr(shellLink), uintptr(unsafe.Pointer(p)))
		}
	}
	if icon != "" {
		if p, err := windows.UTF16PtrFromString(icon); err == nil {
			// 第二个参数是图标序号，0 表示取文件里的第一个图标。
			syscall.SyscallN(comMethod(shellLink, shellLinkSetIcon),
				uintptr(shellLink), uintptr(unsafe.Pointer(p)), 0)
		}
	}

	var persist unsafe.Pointer
	syscall.SyscallN(comMethod(shellLink, iunknownQueryInterface),
		uintptr(shellLink),
		uintptr(unsafe.Pointer(&iidPersistFile)),
		uintptr(unsafe.Pointer(&persist)))
	if persist == nil {
		return fmt.Errorf("获取 IPersistFile 接口失败")
	}
	defer comRelease(persist)

	lnk, err := windows.UTF16PtrFromString(lnkPath)
	if err != nil {
		return err
	}
	// Save(pszFileName, fRemember=TRUE)
	hr2, _, _ := syscall.SyscallN(comMethod(persist, persistFileSave),
		uintptr(persist), uintptr(unsafe.Pointer(lnk)), 1)
	if hr2 != 0 {
		return fmt.Errorf("保存快捷方式失败 (HRESULT=0x%08X)", uint32(hr2))
	}
	return nil
}

// ensureShortcutFromConfig 按配置在桌面创建（或更新）快捷方式。
//
// 目标默认是本程序自己；配置 shortcut_target=browser 时指向目标浏览器。
// shortcut_name 为空用默认名，写成 "none" 表示跳过不创建。
//
// 写到哪个桌面由 shortcut_desktop 决定（默认 auto：只在公共桌面放一个图标，没权限
// 才退回用户桌面，并清掉另一张桌面的重复副本，保证桌面上只有一个图标）。
func ensureShortcutFromConfig(cfg *config, b browserInfo) error {
	// 名称、目标、起始位置、图标、备注的统一计算交给 planShortcut，
	// 这样 shortcut_icon 才能真正独立于 shortcut_target 生效
	// （可以做到“目标指向本程序、图标借用浏览器”）。
	p := planShortcut(cfg.ShortcutName, cfg.ShortcutTarget, cfg.ShortcutIcon, exePath, b.Name, b.ExePath)
	if p.Skip {
		logf("[快捷方式] 配置 shortcut_name=none，跳过创建。")
		return nil
	}

	dirs, otherDirs := resolveDesktopTargets(planDesktopWrite(cfg.ShortcutDesktop))
	if len(dirs) == 0 {
		return fmt.Errorf("未找到可写入的桌面目录")
	}
	logf("[快捷方式] 运行身份: %s（%s）；将创建快捷方式到: %s",
		os.Getenv("USERNAME"), os.Getenv("USERPROFILE"), strings.Join(dirs, " / "))

	var firstErr error
	written := 0
	for _, dir := range dirs {
		lnk := filepath.Join(dir, p.Name)
		existed := false
		if st, err := os.Stat(lnk); err == nil && st.Size() > 0 {
			existed = true
		}
		lnkArgs := ""
		if strings.EqualFold(strings.TrimSpace(cfg.ShortcutTarget), "browser") {
			lnkArgs = strings.TrimSpace(cfg.ShortcutURL)
		}
		if err := writeShellLinkArgs(lnk, p.Target, p.WorkDir, p.Desc, p.Icon, lnkArgs); err != nil {
			logf("[快捷方式] 写入失败 %s: %v", lnk, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		written++
		if existed {
			logf("[快捷方式] 已更新桌面快捷方式: %s → %s（图标: %s）", lnk, p.Target, p.Icon)
		} else {
			logf("[快捷方式] 已在桌面创建快捷方式: %s → %s（图标: %s）", lnk, p.Target, p.Icon)
		}
		// 同一目录里，把早前用默认名创建的旧快捷方式清掉，避免“设为默认浏览器.lnk”
		// 与自定义名两个文件并存。
		removeOwnedShortcutIfExists(filepath.Join(dir, defaultShortcutName+".lnk"), p.Target)
	}
	if written == 0 {
		return firstErr
	}

	// 智能单图标模式：另一张桌面上若还留着同名（或旧默认名）快捷方式，清掉，
	// 否则 Windows 把两张桌面合并显示后会看到两个一模一样的图标。
	for _, dir := range otherDirs {
		removeOwnedShortcutIfExists(filepath.Join(dir, p.Name), p.Target)
		if !strings.EqualFold(p.Name, defaultShortcutName+".lnk") {
			removeOwnedShortcutIfExists(filepath.Join(dir, defaultShortcutName+".lnk"), p.Target)
		}
	}
	return nil
}

// removeOwnedShortcutIfExists 删除指定快捷方式，但仅当它确实指向本程序或本次目标时才删，
// 避免误删用户自己建的同名浏览器快捷方式；删除前先备份到 _removed_shortcuts。
func removeOwnedShortcutIfExists(path, planTarget string) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() == 0 {
		return
	}
	tgt := readShellLinkTarget(path)
	if tgt != "" && !samePath(tgt, exePath) && !samePath(tgt, planTarget) {
		// 指向别的程序，不是本程序建的，保留不动。
		return
	}
	if rmErr := backupAndRemoveShortcut(path); rmErr != nil {
		logf("[快捷方式] 重复快捷方式删除失败 %s: %v", path, rmErr)
	} else {
		logf("[快捷方式] 已删除另一张桌面上的重复快捷方式: %s", path)
	}
}

// publicDesktopDir 返回公共桌面目录（C:\Users\Public\Desktop，所有登录用户共享）。
func publicDesktopDir() (string, error) {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_PublicDesktop, windows.KF_FLAG_DEFAULT); err == nil {
		if s := strings.TrimSpace(p); s != "" {
			return s, nil
		}
	}
	if pub := strings.TrimSpace(os.Getenv("PUBLIC")); pub != "" {
		d := filepath.Join(pub, "Desktop")
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return d, nil
		}
	}
	return "", fmt.Errorf("未找到公共桌面目录")
}

// writableDir 判断目录当前是否可写：在其中建一个临时文件再删掉。
// 普通账户通常没有公共桌面的写权限，管理员 / SYSTEM 才有。
func writableDir(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return false
	}
	f, err := os.CreateTemp(dir, ".setbrowser-wtest-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	_ = os.Remove(name)
	return true
}

// resolveDesktopTargets 按规划返回本次要写入的桌面目录，以及需要去重清理的其它桌面。
//
//	auto（默认，单图标）：公共桌面可写就只写公共桌面（所有登录用户可见、合并显示仅一个
//	图标）；否则只写用户桌面；另一张桌面列入 others 供调用方清掉重复副本。
//	other 模式按配置选一张或两张桌面，others 为空。
func resolveDesktopTargets(plan shortcutDesktopPlan) (dirs, others []string) {
	user, uerr := desktopDir()
	public, perr := publicDesktopDir()
	uniq := appendUnique(nil, user, uerr)
	uniq = appendUnique(uniq, public, perr)
	// 极少数情况下用户桌面与公共桌面解析到同一处。
	same := false
	if uerr == nil && perr == nil && samePath(user, public) {
		same = true
	}

	switch plan.Mode {
	case desktopUser:
		dirs = appendUnique(nil, user, uerr)
	case desktopPublic:
		dirs = appendUnique(nil, public, perr)
	case desktopBoth:
		dirs = uniq
	default: // desktopAuto：只选一个可写桌面，保证桌面上只有一个图标
		if !same && writableDir(public) {
			dirs = appendUnique(nil, public, perr)
			others = appendUnique(nil, user, uerr)
		} else {
			dirs = appendUnique(nil, user, uerr)
			if !same {
				others = appendUnique(nil, public, perr)
			}
		}
	}
	return dirs, others
}

// appendUnique 把解析成功、非空且不重复的目录加入列表。
func appendUnique(dirs []string, d string, err error) []string {
	if err != nil || strings.TrimSpace(d) == "" {
		return dirs
	}
	for _, x := range dirs {
		if samePath(x, d) {
			return dirs
		}
	}
	return append(dirs, d)
}

// doShortcut 是 -shortcut 模式：只创建桌面快捷方式，不改注册表。
func doShortcut() {
	logf("=== setbrowser shortcut 运行于 %s ===", time.Now().Format("2006-01-02 15:04:05"))
	logf("程序: %s", exePath)
	createShortcutFromDisk()
	pinTaskbarFromDisk()
	logf("完成：桌面与任务栏快捷方式已就绪。")
}

// createShortcutFromDisk 读配置、必要时定位浏览器，然后在桌面创建快捷方式。
// 供 -shortcut 模式、普通运行与开机看护三处共用；出错只记日志，不中断主流程。
func createShortcutFromDisk() {
	cfg, err := loadConfig(filepath.Join(exeDir, "config.json"))
	if err != nil {
		logf("[快捷方式] 读取配置失败，跳过创建: %v", err)
		return
	}

	var b browserInfo
	if needBrowserResolve(cfg.ShortcutTarget, cfg.ShortcutIcon) {
		if bb, err := resolveTarget(cfg); err == nil {
			b = bb
		} else {
			logf("[快捷方式] 未能定位目标浏览器（%v），改用本程序的目标与图标。", err)
		}
	}
	if err := ensureShortcutFromConfig(cfg, b); err != nil {
		logf("[快捷方式] 创建失败: %v", err)
	}
}
