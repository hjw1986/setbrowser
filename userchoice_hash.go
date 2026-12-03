package main

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf16"
)

// 本文件实现 Windows 10/11 的 UserChoice 校验哈希（V1 版本，自 Win10 1803 起使用）。
//
// 算法来源：Mozilla Firefox 开源实现 browser/components/shell/WindowsUserChoice.cpp
// （该实现本身逆向自 Christoph Kolbicz 的 SetUserFTA / PS-SFTA）。
//
// 需要特别注意：这个哈希不是网上常说的 HMAC-SHA256。它的真实结构是：
//  1. 把 “关联名 + 用户SID + ProgId + 时间戳(高/低DWORD十六进制) + 固定魔法串”
//     拼成一个字符串，整体转小写；
//  2. 对该字符串的 UTF-16LE 编码（含结尾 NUL）做 MD5；
//  3. 取 MD5 的前两个 DWORD（各与 1 按位或）作为两套乘子；
//  4. 用自定义 scramble 循环得到两个 32 位累加值，异或后拼成 8 字节；
//  5. 对这 8 字节做标准 Base64，即为写入注册表的 Hash。

// userExperienceMagic 是内建在 Windows 里的固定常量，无法推导，只能照抄。
const userExperienceMagic = "User Choice set via Windows User Experience " +
	"{D18B6DD5-6124-4341-9318-804003BAFA0B}"

// filetimeUnixOffset 是 1601-01-01 与 1970-01-01 之间相差的 100ns 数。
const filetimeUnixOffset = 116444736000000000

// floorFiletimeToMinute 抹掉秒与秒以下的部分，对应源码里
// aTimestamp.wSecond / wMilliseconds 被置 0 的处理。
func floorFiletimeToMinute(ft uint64) uint64 {
	const ticksPerMinute = uint64(60) * 10_000_000
	return ft / ticksPerMinute * ticksPerMinute
}

// formatUserChoiceString 生成参与哈希的小写字符串。
// assoc 为关联名（协议形如 “http”，扩展名形如 “.html”，带前导点）。
func formatUserChoiceString(assoc, sid, progID string, filetime uint64) string {
	ft := floorFiletimeToMinute(filetime)
	hi := uint32(ft >> 32)
	lo := uint32(ft & 0xffffffff)

	// 对应 C 里的 "%s%s%s%08lx%08lx%s"，其中高、低位时间戳各占 8 位十六进制。
	s := fmt.Sprintf("%s%s%s%08x%08x%s", assoc, sid, progID, hi, lo, userExperienceMagic)

	// 对应 CharLowerW()：整串转小写。
	return strings.ToLower(s)
}

// wordSwap 对应源码中的 WordSwap()：交换高低 16 位。
func wordSwap(v uint32) uint32 { return (v >> 16) | (v << 16) }

// userChoiceHashV1 对应源码中的 HashString()。
func userChoiceHashV1(input string) string {
	// UTF-16LE 编码，并保留结尾的一个 NUL（源码中 (len+1)*sizeof(wchar_t)）。
	units := utf16.Encode([]rune(input))
	buf := make([]byte, (len(units)+1)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[i*2:], u)
	}

	const blockSize = 8 // 两个 DWORD 一组
	blockCount := len(buf) / blockSize
	if blockCount == 0 {
		return ""
	}

	// MD5 覆盖全部字节（含不完整的尾部块）。
	sum := md5.Sum(buf)
	m0 := binary.LittleEndian.Uint32(sum[0:4]) | 1
	m1 := binary.LittleEndian.Uint32(sum[4:8]) | 1

	c0s := [2][5]uint32{
		{m0, 0xcf98b111, 0x87085b9f, 0x12ceb96d, 0x257e1d83},
		{m1, 0xa27416f5, 0xd38396ff, 0x7c932b89, 0xbfa49f69},
	}
	c1s := [2][5]uint32{
		{m0, 0xef0569fb, 0x689b6b9f, 0x79f8a395, 0xc3efea97},
		{m1, 0xc31713db, 0xddcd1f0f, 0x59c3af2d, 0x35bd1ec9},
	}

	var h0, h1, h0Acc, h1Acc uint32
	for i := 0; i < blockCount; i++ {
		for j := 0; j < 2; j++ {
			c0 := c0s[j]
			c1 := c1s[j]
			off := (i*2 + j) * 4
			in := binary.LittleEndian.Uint32(buf[off : off+4])

			h0 += in
			h0 *= c0[0]
			h0 = wordSwap(h0) * c0[1]
			h0 = wordSwap(h0) * c0[2]
			h0 = wordSwap(h0) * c0[3]
			h0 = wordSwap(h0) * c0[4]
			h0Acc += h0

			h1 += in
			h1 = wordSwap(h1)*c1[1] + h1*c1[0]
			h1 = (h1>>16)*c1[2] + h1*c1[3]
			h1 = wordSwap(h1)*c1[4] + h1
			h1Acc += h1
		}
	}

	out := make([]byte, 8)
	binary.LittleEndian.PutUint32(out[0:4], h0^h1)
	binary.LittleEndian.PutUint32(out[4:8], h0Acc^h1Acc)
	return base64.StdEncoding.EncodeToString(out)
}

// generateUserChoiceHash 是供上层调用的入口：给定关联名、用户 SID、ProgId
// 以及该关联键的最后写入时间（FILETIME，100ns 计数），返回应写入的 Hash。
func generateUserChoiceHash(assoc, sid, progID string, filetime uint64) string {
	return userChoiceHashV1(formatUserChoiceString(assoc, sid, progID, filetime))
}
