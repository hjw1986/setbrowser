//go:build windows

// 盘符枚举：用于“全盘扫描”时列出所有可用的驱动器根目录（含本地盘、可移动盘、
// 映射的网络盘，例如网吧常见的 X: / Y: / Z:）。扫描逻辑在 browserscan.go。
package main

import (
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetLogicalDriveStringsW = windows.NewLazySystemDLL("kernel32.dll").
	NewProc("GetLogicalDriveStringsW")

// logicalDriveRoots 返回所有盘符根，形如 ["C:\\", "D:\\", "Y:\\"]，盘符不存在时返回 nil。
func logicalDriveRoots() []string {
	need, _, _ := procGetLogicalDriveStringsW.Call(0, 0)
	if need == 0 {
		return nil
	}
	buf := make([]uint16, need+1)
	ret, _, _ := procGetLogicalDriveStringsW.Call(
		uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if ret == 0 {
		return nil
	}

	var roots []string
	var cur []uint16
	for _, u := range buf {
		if u == 0 {
			if len(cur) == 0 {
				break
			}
			roots = append(roots, strings.TrimRight(string(utf16.Decode(cur)), "\x00"))
			cur = cur[:0]
			continue
		}
		cur = append(cur, u)
	}
	return roots
}
