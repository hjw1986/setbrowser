//go:build windows

// setbrowser：让“其他程序打开网页链接”时，统一由指定浏览器打开指定网址。
//
// 默认走“链接重定向”：读取当前默认处理程序（UserChoice 指向的 ProgId），
// 改写它的 shell\open\command。该键不受 UCPD 保护，因此无需管理员、无需关闭
// 系统保护、无需重启，运行即生效。配置里只写浏览器名，路径自动识别。
//
// 仍保留 -install：通过关闭 UCPD（需管理员 + 重启一次）把浏览器设成真正的
// 系统默认。两条路互不影响，可按需选用。
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	runValueName   = "SetDefaultBrowser"
	ucpdServiceKey = `SYSTEM\CurrentControlSet\Services\UCPD`
	ucpdTaskName   = `\Microsoft\Windows\AppxDeploymentClient\UCPD velocity`
	watchInterval  = 3 * time.Minute
	maxHashRetries = 5

	// 首页之后要再打开的地址，默认 "%1" 即保留“其他程序点的那条链接”。
	// 需要首页之后固定打开某网址时，在配置里填 redirect_url。
	defaultRedirectURL = "%1"

	// 首页。默认只在浏览器尚未运行时打开一次（home_mode=always 可改成每次都开）。
	// 配置里 home_url 可覆盖，填 "none" 表示不打开首页、只开原链接。
	defaultHomeURL = "https://www.baidu.com"

	stateFileName = "setbrowser.state.json"
)

// 需要接管的四个关联：两个 URL 协议 + 两个网页文件扩展名。
var targetAssocs = []string{"http", "https", ".html", ".htm"}

var (
	exePath string
	exeDir  string
	logPath string
)

func logf(format string, a ...interface{}) {
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[%s] %s\r\n", time.Now().Format("2006-01-02 15:04:05"),
		fmt.Sprintf(format, a...))
}

// ---------------------------------------------------------------------------
// 配置读取
// ---------------------------------------------------------------------------

type config struct {
	DisplayName  string `json:"display_name"`
	ExePath      string `json:"exe_path"`
	ProgID       string `json:"prog_id"`
	ProcessName  string `json:"process_name"`
	RedirectURL  string `json:"redirect_url"`
	HomeURL      string `json:"home_url"`
	HomeMode     string `json:"home_mode"`
	FirstOpenURL string `json:"first_open_url"`
	// Mode 决定“先开首页、再开链接”怎么实现：
	//   launcher（默认）——把打开动作转交本程序，由本程序分两次调起浏览器；
	//   direct ——把两个网址写在一条命令里交给浏览器（旧方案，个别浏览器会吞掉首页）。
	Mode string `json:"mode"`
	// OpenDelayMS 是启动器两次调起浏览器之间的间隔，默认 1500 毫秒。
	OpenDelayMS int `json:"open_delay_ms"`
	// ShortcutName 是桌面快捷方式的文件名（不含 .lnk）；留空用默认名，
	// 写成 "none" 表示不创建。ShortcutTarget 为空指向本程序，"browser" 指向目标浏览器。
	ShortcutName   string `json:"shortcut_name"`
	ShortcutTarget string `json:"shortcut_target"`
	// ShortcutIcon 决定快捷方式的图标来源：留空跟随目标（指向谁用谁的图标）；
	// "browser" 用目标浏览器图标，"self" 用本程序图标，其它值当作图标文件路径。
	// 于是可以做到“目标指向本程序、图标借用浏览器”。
	ShortcutIcon string `json:"shortcut_icon"`
	// ShortcutURL 指定通过桌面/任务栏快捷方式主动打开浏览器时的默认主页。
	// 配合 home_url="none" + mode="direct" 使用时，其他程序调用链接只开目标网址，
	// 只有主动点快捷方式才开这个主页，且不经过启动器中转。
	ShortcutURL string `json:"shortcut_url"`
	// RemoveShortcuts 为 nil 时默认开启：桌面里其他浏览器的快捷方式会被删除；
	// 写成 false 可关闭该行为。
	RemoveShortcuts *bool `json:"remove_other_browser_shortcuts"`
	// RemoveTaskbarShortcuts 为 nil 时默认开启：任务栏里其他浏览器的快捷方式会被删除；
	// 写成 false 可关闭该行为。
	RemoveTaskbarShortcuts *bool `json:"remove_other_browser_taskbar_shortcuts"`
	// TaskbarPin 为 nil 时默认开启：把本程序（或配置目标）固定到任务栏；
	// 写成 false 可关闭该行为。
	TaskbarPin *bool `json:"taskbar_pin"`

	// 下面几项用于“按名字也找不到浏览器”时的全盘扫描兜底。
	// 典型场景：连锁分店/网吧，各机器把绿色版浏览器解压在不同盘符，路径各不相同。

	// SearchAllDrives 为 nil 时默认开启：扫描各盘符查找目标浏览器的可执行文件。
	SearchAllDrives *bool `json:"search_all_drives"`
	// SearchRoots 限定扫描的根目录，如 ["Y:\\","Z:\\"]；为空则扫描所有盘符。
	SearchRoots []string `json:"search_roots"`
	// SearchExeNames 限定要查找的可执行文件名，如 ["chrome.exe"]；为空则按 display_name 推导。
	SearchExeNames []string `json:"search_exe_names"`
	// SearchDepth 是扫描深度（从盘符根向下遍历的层数），默认 4。
	SearchDepth int `json:"search_depth"`
	// SearchTimeoutSec 是一次扫描的时间上限（秒），默认 30。
	SearchTimeoutSec int `json:"search_timeout_sec"`

	// ExePathRetryDrives 为 nil 时默认开启：配置里的 exe_path 在本机不存在时，
	// 先按“相同相对路径、换其它盘符”定点重试一遍，再考虑其它兜底。
	// 连锁分店常见场景：各店目录名一模一样，只是装在 X: / Y: / Z: 不同盘符上。
	ExePathRetryDrives *bool `json:"exe_path_retry_drives"`

	// ShortcutDesktop 决定桌面快捷方式写到哪个桌面：
	//   auto（默认）——智能单图标：公共桌面可写就只写公共桌面（所有登录用户可见、
	//                 桌面上只有一个图标），否则只写用户桌面；并清掉另一张桌面的重复副本；
	//   both        ——用户桌面 + 公共桌面各写一份（合并显示会出现两个图标，一般不用）；
	//   user        ——只写当前身份的用户桌面；
	//   public      ——只写公共桌面（所有登录用户都能看到）。
	// 网吧 / 机房 / 无盘平台的开机命令常以系统或管理员身份在登录前执行，此时“用户桌面”
	// 是那个身份自己的桌面，登录用户看不到快捷方式；默认的 auto 会优先落到公共桌面。
	ShortcutDesktop string `json:"shortcut_desktop"`
}

// sanitizeJSON 容忍几种常见的“手写 JSON”错误：全角标点、裸键名、漏逗号、
// 路径里的单反斜杠。仅为让配置能读进来，不改变语义。
func sanitizeJSON(s string) string {
	s = strings.NewReplacer(
		"\u201c", "\"", "\u201d", "\"", "\u2018", "'", "\u2019", "'",
		"\uff1a", ":", "\uff0c", ",", "\uff1b", ";",
		"\uff3b", "[", "\uff3d", "]", "\uff5b", "{", "\uff5d", "}",
	).Replace(s)

	// 裸键名补引号： { key:  /  , key:
	s = regexp.MustCompile(`([{,]\s*)([A-Za-z_][A-Za-z0-9_]*)(\s*:)`).
		ReplaceAllString(s, `$1"$2"$3`)

	// 两个成员之间漏掉的逗号（两种情况都要补）：
	//  a) 上一个值是字符串/对象/数组，换行后直接跟下一个键
	s = regexp.MustCompile("([\"}\\]])\\s*\\r?\\n\\s*(\")").ReplaceAllString(s, "$1,\n$2")
	//  b) 上一个值是 true / false / null / 数字，换行后直接跟下一个键
	s = regexp.MustCompile(`(?i)(\btrue\b|\bfalse\b|\bnull\b|-?\d+(?:\.\d+)?)\s*\r?\n\s*(")`).ReplaceAllString(s, "$1,\n$2")

	// 反斜杠一律按字面量处理： \\ 先占位，其余单个 \ 变双写
	s = strings.ReplaceAll(s, `\\`, "\x00")
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\x00", `\\`)

	return s
}

// extractField 是“JSON 解析失败”时的兜底抽取：按字段名从原始文本里取出一个简单标量值。
// 只覆盖常见写法，不追求完整 JSON 语义；目的是别让某个字段因格式问题被整体丢掉。
func extractField(raw, key string) string {
	re := regexp.MustCompile(`["“]?` + regexp.QuoteMeta(key) + `["”]?\s*[:：]\s*["“]?([^"”\r\n,}]+)`)
	if m := re.FindStringSubmatch(raw); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func loadConfig(path string) (*config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取配置失败: %v", err)
	}
	raw := string(data)

	nonEmpty := func(c *config) bool {
		return strings.TrimSpace(c.DisplayName) != "" || strings.TrimSpace(c.ExePath) != ""
	}

	// 第一层：严格解析。
	var c config
	if err := json.Unmarshal([]byte(raw), &c); err == nil && nonEmpty(&c) {
		return &c, nil
	}
	// 第二层：容错解析（全角标点、裸键名、漏逗号、单反斜杠）。
	if err := json.Unmarshal([]byte(sanitizeJSON(raw)), &c); err == nil && nonEmpty(&c) {
		return &c, nil
	}
	// 第三层：兜底 —— 逐字段从原文抽取，任何字段都不会被整体丢弃。
	c = config{
		DisplayName:     extractField(raw, "display_name"),
		ExePath:         extractField(raw, "exe_path"),
		ProgID:          extractField(raw, "prog_id"),
		ProcessName:     extractField(raw, "process_name"),
		RedirectURL:     extractField(raw, "redirect_url"),
		HomeURL:         extractField(raw, "home_url"),
		HomeMode:        extractField(raw, "home_mode"),
		FirstOpenURL:    extractField(raw, "first_open_url"),
		Mode:            extractField(raw, "mode"),
		ShortcutName:    extractField(raw, "shortcut_name"),
		ShortcutTarget:  extractField(raw, "shortcut_target"),
		ShortcutIcon:    extractField(raw, "shortcut_icon"),
		ShortcutURL:     extractField(raw, "shortcut_url"),
		ShortcutDesktop: extractField(raw, "shortcut_desktop"),
		SearchRoots:     extractListField(raw, "search_roots"),
		SearchExeNames:  extractListField(raw, "search_exe_names"),
	}
	if v := extractField(raw, "open_delay_ms"); v != "" {
		if n, convErr := strconv.Atoi(strings.TrimSpace(v)); convErr == nil {
			c.OpenDelayMS = n
		}
	}
	if v := extractField(raw, "remove_other_browser_shortcuts"); v != "" {
		b := strings.EqualFold(strings.TrimSpace(v), "true")
		c.RemoveShortcuts = &b
	}
	if v := extractField(raw, "remove_other_browser_taskbar_shortcuts"); v != "" {
		b := strings.EqualFold(strings.TrimSpace(v), "true")
		c.RemoveTaskbarShortcuts = &b
	}
	if v := extractField(raw, "taskbar_pin"); v != "" {
		b := strings.EqualFold(strings.TrimSpace(v), "true")
		c.TaskbarPin = &b
	}
	if v := extractField(raw, "search_all_drives"); v != "" {
		b := strings.EqualFold(strings.TrimSpace(v), "true")
		c.SearchAllDrives = &b
	}
	if v := extractField(raw, "search_depth"); v != "" {
		if n, convErr := strconv.Atoi(strings.TrimSpace(v)); convErr == nil {
			c.SearchDepth = n
		}
	}
	if v := extractField(raw, "search_timeout_sec"); v != "" {
		if n, convErr := strconv.Atoi(strings.TrimSpace(v)); convErr == nil {
			c.SearchTimeoutSec = n
		}
	}
	if nonEmpty(&c) {
		logf("[配置] JSON 无法解析，已改为逐字段抽取读取。")
		return &c, nil
	}
	return nil, fmt.Errorf("配置里读不到 display_name")
}

// ---------------------------------------------------------------------------
// 浏览器发现与匹配
// ---------------------------------------------------------------------------

type browserInfo struct {
	Name        string // 显示名
	ValueName   string // RegisteredApplications 里的值名，如 “Quark”
	ProgID      string // 如 QuarkHTM
	ProcessName string // 如 quark.exe
	ExePath     string
	Scope       string // 本机级 / 用户级
}

func isExe(p string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(p)), ".exe")
}

// exeUsable 判断一个路径是不是“确实存在的 exe 文件”。
func exeUsable(p string) bool {
	if !isExe(p) {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// extractExePath 从 “"C:\a b\b.exe" -- "%1"” 这类打开命令里取出 exe 路径。
func extractExePath(cmd string) string {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return ""
	}
	if cmd[0] == '"' {
		if i := strings.Index(cmd[1:], `"`); i >= 0 {
			return cmd[1 : 1+i]
		}
	}
	if i := strings.Index(strings.ToLower(cmd), ".exe"); i >= 0 {
		return strings.TrimSpace(cmd[:i+4])
	}
	return cmd
}

func discoverBrowsers() []browserInfo {
	var out []browserInfo

	type rootDef struct {
		base  registry.Key
		path  string
		scope string
	}
	roots := []rootDef{
		{registry.LOCAL_MACHINE, `SOFTWARE\RegisteredApplications`, "本机级"},
		{registry.CURRENT_USER, `Software\RegisteredApplications`, "用户级"},
	}

	seen := map[string]bool{}

	for _, rd := range roots {
		appKey, err := registry.OpenKey(rd.base, rd.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		names, err := appKey.ReadValueNames(0)
		if err != nil {
			appKey.Close()
			continue
		}
		for _, appName := range names {
			capPath, _, err := appKey.GetStringValue(appName)
			if err != nil || strings.TrimSpace(capPath) == "" {
				continue
			}
			b, ok := loadCapability(appName, capPath, rd.scope)
			if !ok {
				continue
			}
			key := strings.ToLower(b.ExePath + "|" + b.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, b)
		}
		appKey.Close()
	}
	return out
}

func loadCapability(appName, capPath, scope string) (browserInfo, bool) {
	paths := []string{capPath}
	if !strings.HasPrefix(strings.ToLower(capPath), "software\\") {
		paths = append(paths, `SOFTWARE\`+capPath)
	}
	paths = append(paths, `SOFTWARE\WOW6432Node\`+capPath)

	var capKey registry.Key
	var usedBase registry.Key
	var usedPath string
	found := false
	for _, base := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		for _, p := range paths {
			k, err := registry.OpenKey(base, p, registry.QUERY_VALUE)
			if err == nil {
				capKey, usedBase, usedPath, found = k, base, p, true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		return browserInfo{}, false
	}

	b := browserInfo{Name: appName, ValueName: appName, Scope: scope}

	if v, _, err := capKey.GetStringValue("ApplicationName"); err == nil && strings.TrimSpace(v) != "" {
		b.Name = strings.TrimSpace(v)
	}
	if ua, err := registry.OpenKey(capKey, `URLAssociations`, registry.QUERY_VALUE); err == nil {
		if v, _, err := ua.GetStringValue("http"); err == nil {
			b.ProgID = strings.TrimSpace(v)
		} else if v, _, err := ua.GetStringValue("https"); err == nil {
			b.ProgID = strings.TrimSpace(v)
		}
		ua.Close()
	}
	if v, _, err := capKey.GetStringValue("ApplicationIcon"); err == nil {
		p := strings.TrimSpace(strings.SplitN(v, ",", 2)[0])
		p = strings.Trim(p, `"`)
		if isExe(p) {
			b.ExePath = p
		}
	}
	capKey.Close()

	// 回退一：客户端根键下的 shell\open\command
	if !isExe(b.ExePath) {
		clientRoot := strings.TrimSuffix(usedPath, `\Capabilities`)
		if k, err := registry.OpenKey(usedBase, clientRoot+`\shell\open\command`, registry.QUERY_VALUE); err == nil {
			if v, _, err := k.GetStringValue(""); err == nil {
				b.ExePath = extractExePath(v)
			}
			k.Close()
		}
	}
	// 回退二：客户端根键的默认值
	if !isExe(b.ExePath) {
		clientRoot := strings.TrimSuffix(usedPath, `\Capabilities`)
		if k, err := registry.OpenKey(usedBase, clientRoot, registry.QUERY_VALUE); err == nil {
			if v, _, err := k.GetStringValue(""); err == nil {
				b.ExePath = extractExePath(v)
			}
			k.Close()
		}
	}

	if b.ProcessName == "" && b.ExePath != "" {
		b.ProcessName = strings.ToLower(filepath.Base(b.ExePath))
	}
	if b.Name == "" {
		b.Name = appName
	}
	return b, true
}

// 中文名 → 英文关键词，解决 “夸克浏览器” 对 “Quark” 这类跨语言匹配。
var nameAliases = []struct {
	contains string
	keywords []string
}{
	{"夸克", []string{"quark"}},
	{"360安全", []string{"360se", "360safe"}},
	{"360极速", []string{"360chrome", "chrome360"}},
	{"火狐", []string{"firefox"}},
	{"谷歌", []string{"chrome"}},
	{"微软", []string{"edge", "msedge"}},
	{"猎豹", []string{"liebao"}},
	{"搜狗", []string{"sogou"}},
	{"遨游", []string{"maxthon"}},
	{"百分", []string{"centbrowser"}},
	{"世界之窗", []string{"theworld"}},
	{"qq", []string{"qqbrowser"}},
	{"uc", []string{"uc"}},
	{"yandex", []string{"yandex"}},
	{"opera", []string{"opera"}},
	{"brave", []string{"brave"}},
	{"vivaldi", []string{"vivaldi"}},
}

func matchKeywords(displayName string) []string {
	lower := strings.ToLower(strings.TrimSpace(displayName))
	var kws []string
	for _, a := range nameAliases {
		if strings.Contains(lower, a.contains) {
			kws = append(kws, a.keywords...)
		}
	}
	for _, tok := range regexp.MustCompile(`[a-z0-9][a-z0-9._-]+`).FindAllString(lower, -1) {
		tok = strings.Trim(tok, ".")
		if len(tok) >= 2 {
			kws = append(kws, tok)
		}
	}
	if lower != "" {
		kws = append(kws, lower)
	}
	return kws
}

func matchBrowser(browsers []browserInfo, keywords []string) (browserInfo, bool) {
	best, bestScore := -1, 0
	for i, b := range browsers {
		hay := strings.ToLower(b.Name + " " + b.ValueName + " " +
			b.ProcessName + " " + filepath.Base(b.ExePath))
		procBase := strings.ToLower(strings.TrimSuffix(filepath.Base(b.ExePath), ".exe"))
		valueLower := strings.ToLower(b.ValueName)
		for _, kw := range keywords {
			if kw == "" {
				continue
			}
			if !strings.Contains(hay, kw) {
				continue
			}
			score := len(kw)
			if kw == procBase || kw == valueLower || kw == lower(b.Name) {
				score += 100
			}
			if b.ProgID != "" {
				score += 3
			}
			if score > bestScore {
				bestScore, best = score, i
			}
		}
	}
	if best < 0 {
		return browserInfo{}, false
	}
	return browsers[best], true
}

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// capitalizeASCII 把首字母改成大写；首字符不是 ASCII 字母时退回通用前缀。
func capitalizeASCII(s string) string {
	if s == "" {
		return "Browser"
	}
	c := s[0]
	if c >= 'a' && c <= 'z' {
		return string(c-'a'+'A') + s[1:]
	}
	if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
		return s
	}
	return "Browser" + s
}

// findProgIDForExe 在 HKEY_CLASSES_ROOT 里找打开命令指向该 exe 的 ProgId。
func findProgIDForExe(exe string) string {
	if exe == "" {
		return ""
	}
	names, err := registry.CLASSES_ROOT.ReadSubKeyNames(0)
	if err != nil {
		return ""
	}
	target := strings.ToLower(filepath.Base(exe))
	for _, n := range names {
		if strings.HasPrefix(n, ".") || strings.HasPrefix(n, "AppX") || strings.Contains(n, `\`) {
			continue
		}
		k, err := registry.OpenKey(registry.CLASSES_ROOT, n+`\shell\open\command`, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetStringValue("")
		k.Close()
		if err != nil {
			continue
		}
		if strings.Contains(strings.ToLower(v), target) {
			return n
		}
	}
	return ""
}

func resolveTarget(cfg *config) (browserInfo, error) {
	browsers := discoverBrowsers()
	logf("系统已注册的浏览器共 %d 个:", len(browsers))
	for _, b := range browsers {
		logf("  - %s | 进程=%s | ProgId=%s | 路径=%s | %s",
			b.Name, b.ProcessName, b.ProgID, b.ExePath, b.Scope)
	}

	// 配置里给了 exe_path、但文件实际不存在时，先做一件事：按“相同相对路径、换其它盘符”
	// 定点重试（连锁分店/网吧常见：目录名一模一样，只是装在 X:/Y:/Z: 不同盘符上）。
	// 命中就直接改用它，比全盘扫描快得多；都没命中才忽略该路径、退回按浏览器名自动查找。
	if raw := strings.TrimSpace(cfg.ExePath); raw != "" {
		p := normalizeWinPath(raw)
		if !exeUsable(p) {
			if q, ok := retryExePathOnOtherDrives(cfg, p); ok {
				cfg.ExePath = q
			} else {
				logf("[提示] 配置里的 exe_path 指向的文件不存在: %s（原始写法: %s），已忽略，改为按浏览器名自动查找。", p, raw)
				cfg.ExePath = ""
			}
		}
	}

	// 配置里显式给了存在的 exe 路径：直接使用，不依赖系统注册，
	// 这样绿色版/便携版浏览器（未写入 RegisteredApplications）也能用。
	if raw := strings.TrimSpace(cfg.ExePath); raw != "" {
		p := normalizeWinPath(raw)
		if _, err := os.Stat(p); err != nil {
			return browserInfo{}, fmt.Errorf("配置里的 exe_path 指向的文件不存在: %s（原始写法: %s）", p, raw)
		}
		// 系统里已注册同一路径时，沿用它的显示名与 ProgId。
		for _, b := range browsers {
			if strings.EqualFold(b.ExePath, p) {
				logf("按配置路径匹配到已注册浏览器: %s（%s）", b.Name, b.ExePath)
				return b, nil
			}
		}
		b := browserInfo{
			Name:        strings.TrimSpace(cfg.DisplayName),
			ExePath:     p,
			ProcessName: strings.ToLower(filepath.Base(p)),
			Scope:       "配置",
		}
		if strings.TrimSpace(cfg.ProcessName) != "" {
			b.ProcessName = strings.ToLower(strings.TrimSpace(cfg.ProcessName))
		}
		if b.Name == "" {
			b.Name = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		}
		switch {
		case strings.TrimSpace(cfg.ProgID) != "":
			b.ProgID = strings.TrimSpace(cfg.ProgID)
		default:
			if bp := findProgIDForExe(p); bp != "" {
				b.ProgID = bp
				logf("未在系统里读到 ProgId，从注册表反查得到: %s", bp)
			} else {
				baseName := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
				b.ProgID = capitalizeASCII(baseName) + "HTML"
				logf("未在系统里读到 ProgId，按进程名生成: %s", b.ProgID)
			}
		}
		logf("使用配置指定的程序路径: %s（ProgId=%s，绿色版/便携版模式）", b.ExePath, b.ProgID)
		return b, nil
	}

	// 配置里显式给了 ProgId 时，优先精确匹配。
	if strings.TrimSpace(cfg.ProgID) != "" {
		for _, b := range browsers {
			if strings.EqualFold(b.ProgID, cfg.ProgID) {
				return b, nil
			}
		}
	}

	kws := matchKeywords(cfg.DisplayName)
	b, ok := matchBrowser(browsers, kws)
	if ok && !exeUsable(b.ExePath) {
		logf("[提示] 系统注册里匹配到 %s，但它的程序路径不可用: %q（常见于卸载残留），继续查找。",
			b.Name, b.ExePath)
		ok = false
	}

	if !ok {
		// 系统注册里找不到可用的浏览器：按盘符扫描兜底。
		// 连锁分店 / 网吧常见：浏览器是绿色版，各机器解压在不同盘符，路径各不相同。
		if p, found := scanForBrowserExe(cfg); found {
			return browserFromScanPath(cfg, p), nil
		}
		return browserInfo{}, fmt.Errorf("没能在已注册浏览器里匹配到 %q（尝试的关键词: %v）；"+
			"也没能在各盘符中扫描到对应程序。可在 config.json 里用 exe_path 指定完整路径，"+
			`或用 search_roots 指定要扫描的盘符（如 ["Y:\\","Z:\\"]）`,
			cfg.DisplayName, kws)
	}

	if strings.TrimSpace(b.ProgID) == "" {
		if p := findProgIDForExe(b.ExePath); p != "" {
			b.ProgID = p
			logf("未读到 ProgId，从注册表反查得到: %s", p)
		} else {
			baseName := strings.TrimSuffix(filepath.Base(b.ExePath), filepath.Ext(b.ExePath))
			b.ProgID = capitalizeASCII(baseName) + "HTML"
			logf("未读到 ProgId，按进程名生成: %s", b.ProgID)
		}
	}
	return b, nil
}

// retryExePathOnOtherDrives 处理“同一相对路径、盘符不同”的连锁分店场景：
// 配置里写 G:\通用工具\谷歌浏览器\win10\chrome.exe，而这家店把同样的目录放在 Y: 盘，
// 直接按相同路径换个盘符试一遍即可命中，不必全盘扫描。
// 返回命中的完整路径；未开启、整体不是盘符路径或都没命中时返回 ("", false)。
func retryExePathOnOtherDrives(cfg *config, p string) (string, bool) {
	if _, _, ok := splitDriveLetter(p); !ok {
		return "", false
	}
	if cfg.ExePathRetryDrives != nil && !*cfg.ExePathRetryDrives {
		logf("[路径] 配置已关闭“按盘符重试”（exe_path_retry_drives=false），跳过。")
		return "", false
	}
	roots := scanRoots(cfg)
	// 配置里用 search_roots 限定了盘符时，就严格只在这些盘里找，不再回头去扫其它盘符，
	// 避免“只让找 Z/Y/X/W”却被拖到别的盘上转一圈。
	if len(cfg.SearchRoots) > 0 {
		logf("[路径] 已限定只在配置的盘符里按相同路径查找: %v", roots)
	}
	hit, tried, ok := retryPathOnOtherDrives(p, roots, exeUsable)
	if ok {
		logf("[路径] 原路径不在本机，已按相同路径换盘符匹配到: %s（共尝试 %d 个盘符）", hit, len(tried))
		return hit, true
	}
	if len(tried) > 0 {
		logf("[路径] 已按相同路径尝试其它盘符（%v），均未找到。", tried)
	}
	return "", false
}

// 扫描结果在进程内缓存：看护模式（-watch）每隔几分钟就会重新定位一次浏览器，
// 若不缓存，在“配置里没写有效 exe_path、系统里也没注册”的机器上会每轮都扫一遍盘。
var (
	scanCacheLoaded bool
	scanCachePath   string
)

// scanForBrowserExe 在配置允许时扫描各盘符，查找目标浏览器的可执行文件。
// 返回找到的完整路径；未开启扫描或没找到时返回 ("", false)。
func scanForBrowserExe(cfg *config) (string, bool) {
	if scanCacheLoaded {
		if scanCachePath != "" {
			logf("[扫描] 沿用本进程已缓存的扫描结果: %s", scanCachePath)
			return scanCachePath, true
		}
		return "", false
	}
	if cfg.SearchAllDrives != nil && !*cfg.SearchAllDrives {
		logf("[扫描] 配置已关闭全盘扫描（search_all_drives=false），跳过。")
		return "", false
	}
	roots := scanRoots(cfg)
	if len(roots) == 0 {
		return "", false
	}
	names := filterExeNames(matchKeywords(cfg.DisplayName), cfg.SearchExeNames, cfg.ProcessName)
	if len(names) == 0 {
		logf("[扫描] 无法从 display_name=%q 推导出要查找的程序名，可在配置里写 search_exe_names。",
			cfg.DisplayName)
		return "", false
	}
	depth := cfg.SearchDepth
	if depth <= 0 {
		depth = defaultScanDepth
	}
	timeout := cfg.SearchTimeoutSec
	if timeout <= 0 {
		timeout = defaultScanTimeoutSec
	}
	logf("[扫描] 系统里未找到 %q，开始扫描各盘符查找 %v（根目录: %v，深度: %d，上限: %d 秒）…",
		cfg.DisplayName, names, roots, depth, timeout)

	start := time.Now()
	p, found := findExeUnderRoots(roots, names, depth, time.Now().Add(time.Duration(timeout)*time.Second))
	scanCacheLoaded = true
	if !found {
		logf("[扫描] 扫描结束（耗时 %s），未找到 %v。", time.Since(start).Round(time.Millisecond), names)
		return "", false
	}
	scanCachePath = p
	logf("[扫描] 扫描结束（耗时 %s），找到: %s", time.Since(start).Round(time.Millisecond), p)
	return p, true
}

// scanRoots 算出要扫描的根目录：配置里 search_roots 优先，否则取所有盘符。
func scanRoots(cfg *config) []string {
	var roots []string
	add := func(r string) {
		r = strings.TrimSpace(normalizeWinPath(r))
		if r == "" {
			return
		}
		// 盘符形式统一补上反斜杠，避免 filepath.Join("Y:", "x") 拼成 "Y:x"。
		if len(r) == 2 && r[1] == ':' {
			r += `\`
		}
		roots = append(roots, r)
	}
	for _, r := range cfg.SearchRoots {
		add(r)
	}
	if len(roots) > 0 {
		return roots
	}
	for _, r := range logicalDriveRoots() {
		add(r)
	}
	return roots
}

// browserFromScanPath 用扫描到的路径组装 browserInfo：显示名沿用配置，
// ProgId 尽量从注册表反查、否则按进程名生成；系统里已注册同一路径时沿用它的名字。
func browserFromScanPath(cfg *config, exe string) browserInfo {
	b := browserInfo{
		Name:        strings.TrimSpace(cfg.DisplayName),
		ExePath:     exe,
		ProcessName: strings.ToLower(filepath.Base(exe)),
		Scope:       "全盘扫描",
	}
	if strings.TrimSpace(cfg.ProcessName) != "" {
		b.ProcessName = strings.ToLower(strings.TrimSpace(cfg.ProcessName))
	}
	if b.Name == "" {
		b.Name = strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	}
	switch {
	case strings.TrimSpace(cfg.ProgID) != "":
		b.ProgID = strings.TrimSpace(cfg.ProgID)
	default:
		if bp := findProgIDForExe(exe); bp != "" {
			b.ProgID = bp
			logf("[扫描] 从注册表反查到 ProgId: %s", bp)
		} else {
			baseName := strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
			b.ProgID = capitalizeASCII(baseName) + "HTML"
			logf("[扫描] 按进程名生成 ProgId: %s", b.ProgID)
		}
	}
	// 系统里已注册同一路径时，优先沿用它的名字与 ProgId。
	for _, rb := range discoverBrowsers() {
		if rb.ExePath != "" && strings.EqualFold(rb.ExePath, exe) {
			if rb.Name != "" {
				b.Name = rb.Name
			}
			if rb.ProgID != "" {
				b.ProgID = rb.ProgID
			}
			if rb.ValueName != "" {
				b.ValueName = rb.ValueName
			}
			break
		}
	}
	logf("[扫描] 使用扫描到的程序路径: %s（ProgId=%s）", b.ExePath, b.ProgID)
	return b
}

// ---------------------------------------------------------------------------
// 权限与 UCPD
// ---------------------------------------------------------------------------

func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func runHidden(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func ucpdStartValue() (uint64, bool) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, ucpdServiceKey, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("Start")
	if err != nil {
		return 0, false
	}
	return v, true
}

func ucpdDisabled() bool {
	if v, ok := ucpdStartValue(); ok && v == 4 {
		return true
	}
	// 策略层关闭同样算已禁用
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Policies\Microsoft\Windows\System`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetIntegerValue("EnableUCPD"); err == nil && v == 0 {
			return true
		}
	}
	return false
}

func ucpdRunning() bool {
	out, err := runHidden("sc", "query", "UCPD")
	if err != nil && out == "" {
		return false
	}
	return strings.Contains(strings.ToUpper(out), "RUNNING")
}

func disableUCPD() error {
	// 途径一：策略开关。这是 UCPD 驱动的“总闸”，设为 0 即停用保护。
	if k, _, err := registry.CreateKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Policies\Microsoft\Windows\System`, registry.SET_VALUE); err == nil {
		if err := k.SetDWordValue("EnableUCPD", 0); err != nil {
			logf("写入 EnableUCPD 策略未成功: %v", err)
		} else {
			logf("已写入策略 HKLM\\SOFTWARE\\Policies\\Microsoft\\Windows\\System\\EnableUCPD=0")
		}
		k.Close()
	} else {
		logf("打开策略键失败: %v", err)
	}

	// 途径二：把驱动服务本身设为禁用（双保险，也应对只有其一生效的系统版本）。
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, ucpdServiceKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开 UCPD 服务键失败: %v", err)
	}
	err = k.SetDWordValue("Start", 4)
	k.Close()
	if err != nil {
		return fmt.Errorf("写入 UCPD Start=4 失败: %v", err)
	}

	// 禁用会自动把驱动拉回来的计划任务
	if out, err := runHidden("schtasks", "/change", "/disable", "/tn", ucpdTaskName); err != nil {
		logf("禁用 UCPD velocity 计划任务未成功（可能不存在）: %v %s", err, strings.TrimSpace(out))
	} else {
		logf("已禁用 UCPD velocity 计划任务")
	}
	return nil
}

func relaunchElevated(extraArgs ...string) error {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exePath)
	argStr, _ := windows.UTF16PtrFromString(strings.Join(extraArgs, " "))
	return windows.ShellExecute(0, verb, file, argStr, nil, 1 /* SW_SHOWNORMAL */)
}

// ---------------------------------------------------------------------------
// UserChoice 写入
// ---------------------------------------------------------------------------

func currentUserSID() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

func assocKeyPath(assoc string) string {
	if strings.HasPrefix(assoc, ".") {
		return `SOFTWARE\Microsoft\Windows\CurrentVersion\Explorer\FileExts\` + assoc
	}
	return `SOFTWARE\Microsoft\Windows\Shell\Associations\UrlAssociations\` + assoc
}

func toFiletime(t time.Time) uint64 {
	return uint64(t.UnixNano()/100) + filetimeUnixOffset
}

// writeUserChoice 写入某个关联的 UserChoice 键（ProgId + Hash）。
// Hash 必须与键的最后写入时间匹配，因此写入后回读校验，跨分钟则重来。
func writeUserChoice(assoc, progID, sid string) (string, error) {
	keyPath := assocKeyPath(assoc) + `\UserChoice`

	for attempt := 0; attempt < maxHashRetries; attempt++ {
		_ = registry.DeleteKey(registry.CURRENT_USER, keyPath)

		k, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath,
			registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			return "", fmt.Errorf("创建键失败: %v", err)
		}
		if err := k.SetStringValue("ProgId", progID); err != nil {
			k.Close()
			return "", fmt.Errorf("写入 ProgId 失败: %v", err)
		}
		ki, err := k.Stat()
		if err != nil {
			k.Close()
			return "", fmt.Errorf("读取键写入时间失败: %v", err)
		}
		hash := generateUserChoiceHash(assoc, sid, progID, toFiletime(ki.ModTime()))
		if err := k.SetStringValue("Hash", hash); err != nil {
			k.Close()
			return "", fmt.Errorf("写入 Hash 失败: %v", err)
		}
		ki2, err := k.Stat()
		k.Close()
		if err != nil {
			continue
		}
		if got := generateUserChoiceHash(assoc, sid, progID, toFiletime(ki2.ModTime())); got == hash {
			return hash, nil
		}
	}
	return "", fmt.Errorf("哈希回读校验多次未通过（很可能跨越了分钟边界，请重试）")
}

func applyToBrowser(b browserInfo, sid string) (int, error) {
	ok := 0
	var firstErr error
	for _, a := range targetAssocs {
		if _, err := writeUserChoice(a, b.ProgID, sid); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %v", a, err)
			}
			logf("  [失败] %s -> %s: %v", a, b.ProgID, err)
			continue
		}
		ok++
		logf("  [完成] %s -> %s", a, b.ProgID)
	}
	return ok, firstErr
}

func userChoiceValid(assoc, sid string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		assocKeyPath(assoc)+`\UserChoice`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	prog, _, err := k.GetStringValue("ProgId")
	if err != nil {
		return false
	}
	stored, _, err := k.GetStringValue("Hash")
	if err != nil {
		return false
	}
	ki, err := k.Stat()
	if err != nil {
		return false
	}
	return generateUserChoiceHash(assoc, sid, prog, toFiletime(ki.ModTime())) == stored
}

func currentDefaultProgID(assoc string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		assocKeyPath(assoc)+`\UserChoice`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue("ProgId")
	if err != nil {
		return ""
	}
	return v
}

// ---------------------------------------------------------------------------
// 端到端验证：问系统“现在由谁打开某关联”
// ---------------------------------------------------------------------------

var (
	shlwapiDLL            = windows.NewLazySystemDLL("shlwapi.dll")
	procAssocQueryStringW = shlwapiDLL.NewProc("AssocQueryStringW")
)

func assocQueryExecutable(assoc string) string {
	const (
		assocfNone         = 0
		assocstrExecutable = 2
	)
	buf := make([]uint16, 2048)
	n := uint32(len(buf))
	p, err := windows.UTF16PtrFromString(assoc)
	if err != nil {
		return ""
	}
	hr, _, _ := procAssocQueryStringW.Call(
		uintptr(assocfNone), uintptr(assocstrExecutable),
		uintptr(unsafe.Pointer(p)), 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)),
	)
	if hr != 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// ---------------------------------------------------------------------------
// 开机看护
// ---------------------------------------------------------------------------

func registerWatchdog() error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(runValueName, fmt.Sprintf(`"%s" -watch -silent`, exePath))
}

func unregisterWatchdog() {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	_ = k.DeleteValue(runValueName)
}

// doAuto 登记“开机静默执行”：写入开机自启项，命令带 -silent，
// 开机时只改注册表、不会打开浏览器；登记后立即静默执行一次。
func doAuto() {
	logf("=== setbrowser auto 运行于 %s ===", time.Now().Format("2006-01-02 15:04:05"))
	logf("程序: %s", exePath)
	if err := registerWatchdog(); err != nil {
		logf("[错误] 写入开机自启项失败: %v", err)
		return
	}
	logf("已登记开机自启项：开机时静默执行，只改注册表、不会打开浏览器。")
	doRedirect(false, false)
}

// doBoot 是“开机一次性”模式：供网吧 / 机房 / 无盘平台的“开机命令 / 启动项”直接调用。
// 一次做完静默接管、准备桌面快捷方式、清理其他浏览器快捷方式，随后立即退出、不留驻进程，
// 也不写本机 Run 自启项（开机通道已由外部平台负责）。
func doBoot() {
	doRedirect(false, true)
}

// isProcessRunning 判断指定映像名（如 quark.exe）的进程是否正在运行。
// 用于“首页只在浏览器还没开着时打开一次”的判断。
func isProcessRunning(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return false
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		logf("[open] 枚举进程失败: %v", err)
		return false
	}
	defer windows.CloseHandle(snapshot)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snapshot, &pe); err != nil {
		logf("[open] 读取进程列表失败: %v", err)
		return false
	}
	for {
		if strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), name) {
			return true
		}
		if err := windows.Process32Next(snapshot, &pe); err != nil {
			break
		}
	}
	return false
}

// launchBrowser 调起目标浏览器：home 非空则打开该网址，否则只启动浏览器。
// 进程与调用方分离，本程序随即退出，不留窗口。
func launchBrowser(exe, home string) {
	if !isExe(exe) {
		logf("[提示] 未找到可用于打开的浏览器路径，跳过打开浏览器")
		return
	}
	var args []string
	if strings.TrimSpace(home) != "" {
		args = append(args, strings.TrimSpace(home))
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := cmd.Start(); err != nil {
		logf("[提示] 打开浏览器失败: %v", err)
		return
	}
	go func() { _ = cmd.Wait() }()
	if len(args) > 0 {
		logf("已调用 %s 打开 %s", filepath.Base(exe), args[0])
	} else {
		logf("已调用 %s", filepath.Base(exe))
	}
}

// checkStartupFolder 检查“启动”文件夹里是否放着本程序，提醒用户那里会开机运行。
func checkStartupFolder() {
	appdata := os.Getenv("APPDATA")
	if appdata == "" {
		return
	}
	dir := filepath.Join(appdata, `Microsoft\Windows\Start Menu\Programs\Startup`)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	self := strings.ToLower(filepath.Base(exePath))
	for _, e := range ents {
		n := strings.ToLower(e.Name())
		if strings.Contains(n, "setbrowser") || n == self {
			logf("[提示] “启动”文件夹里有 %s，它会让本程序在开机时运行；若要它静默，请删除该快捷方式，改用 setbrowser.exe -auto 登记。", e.Name())
		}
	}
}

// ---------------------------------------------------------------------------
// 链接重定向：改写“当前默认处理程序”的打开命令
//
// Win10 1703 起，http/https 由 UserChoice 键决定，该键带哈希校验且受 UCPD 保护，
// 第三方写入会被拒。但 UserChoice 只记“用哪个 ProgId”，真正执行什么命令取决于
// 该 ProgId 的 shell\open\command —— 这个键不受保护。于是读取当前默认 ProgId、
// 改写它的打开命令，就能让所有网页链接都由指定浏览器打开指定网址，
// 无需管理员、无需关闭 UCPD、无需重启。
// ---------------------------------------------------------------------------

type redirectState struct {
	Entries       []redirectEntry `json:"entries"`
	FirstOpenDone bool            `json:"first_open_done"`
}

type redirectEntry struct {
	Assoc     string `json:"assoc"`
	ProgID    string `json:"prog_id"`
	PrevValue string `json:"prev_value"`
	HadPrev   bool   `json:"had_prev"`
}

func statePath() string { return filepath.Join(exeDir, stateFileName) }

func loadState() *redirectState {
	st := &redirectState{}
	if data, err := os.ReadFile(statePath()); err == nil {
		_ = json.Unmarshal(data, st)
	}
	return st
}

func saveState(st *redirectState) {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(statePath(), data, 0644)
}

func redirectURL(cfg *config) string {
	if u := strings.TrimSpace(cfg.RedirectURL); u != "" {
		return u
	}
	return defaultRedirectURL
}

// homeURL 返回每次打开链接前先打开的首页；返回空串表示不额外打开首页。
func homeURL(cfg *config) string {
	v := strings.TrimSpace(cfg.HomeURL)
	switch strings.ToLower(v) {
	case "none", "off", "no", "-":
		return ""
	}
	if v != "" {
		return v
	}
	return defaultHomeURL
}

// writeRedirectCommandRaw 直接把某 ProgId 的打开命令设为 command 原文，
// 返回改写前的命令以便还原。command 里用 %1 代表被点的链接。
func writeRedirectCommandRaw(progID, command string) (prev string, hadPrev bool, err error) {
	if strings.HasPrefix(progID, "AppX") {
		return "", false, fmt.Errorf("ProgId %q 为应用包（AppX），不支持改写", progID)
	}
	cmdPath := `Software\Classes\` + progID + `\shell\open\command`

	if k, e := registry.OpenKey(registry.CURRENT_USER, cmdPath, registry.QUERY_VALUE); e == nil {
		if v, _, e2 := k.GetStringValue(""); e2 == nil {
			prev, hadPrev = v, true
		}
		k.Close()
	}

	k, _, err := registry.CreateKey(registry.CURRENT_USER, cmdPath, registry.SET_VALUE)
	if err != nil {
		return "", false, err
	}
	defer k.Close()

	if err := k.SetStringValue("", command); err != nil {
		return "", false, err
	}
	// 原键若带委托执行（DelegateExecute），默认命令会被忽略，清空它让命令生效。
	_ = k.SetStringValue("DelegateExecute", "")
	return prev, hadPrev, nil
}

// writeRedirectCommand 把某 ProgId 的打开命令改成“先开 home，再开 link”。
// link 传 "%1" 表示保留被点的原链接；home 为空则只开 link。
func writeRedirectCommand(progID, exe, home, link string) (prev string, hadPrev bool, err error) {
	return writeRedirectCommandRaw(progID, buildOpenCommand(exe, home, link))
}

// launcherMode 读配置里的 mode 字段：返回 "direct" 或 "launcher"（默认）。
func launcherMode(cfg *config) string {
	switch strings.ToLower(strings.TrimSpace(cfg.Mode)) {
	case "direct", "raw", "inline":
		return "direct"
	}
	return "launcher"
}

// openDelay 返回启动器两次调起浏览器之间的间隔，默认 1500 毫秒。
func openDelay(cfg *config) time.Duration {
	if cfg.OpenDelayMS > 0 {
		return time.Duration(cfg.OpenDelayMS) * time.Millisecond
	}
	return 1500 * time.Millisecond
}

// doOpenURL 是“被其他程序调用”时走的启动器：按“先首页、后链接”的顺序
// 分两次调起目标浏览器。这样首页不依赖浏览器对多网址参数的处理，
// 避免“一次传入多个网址时只打开一个”的吞 URL 问题。
func doOpenURL(rawURL string) {
	cfg, err := loadConfig(filepath.Join(exeDir, "config.json"))
	if err != nil {
		logf("[open] 读取配置失败: %v", err)
		return
	}
	b, err := resolveTarget(cfg)
	if err != nil {
		logf("[open] %v", err)
		return
	}
	home := homeURL(cfg)
	link := strings.TrimSpace(rawURL)
	if r := strings.TrimSpace(redirectURL(cfg)); r != "" && r != "%1" {
		link = r
	}

	// 首页默认只在“浏览器还没开着”时打开一次；浏览器已在运行时只打开被点的链接，
	// 避免每点一次链接就多堆一个首页标签。配置 home_mode=always 可改回每次都开。
	proc := b.ProcessName
	if strings.TrimSpace(proc) == "" {
		proc = strings.ToLower(filepath.Base(b.ExePath))
	}
	alreadyRunning := isProcessRunning(proc)
	if home != "" && !shouldOpenHome(home, cfg.HomeMode, alreadyRunning) {
		logf("[open] %s 已在运行，本次只打开被点的链接，不打开首页", proc)
		home = ""
	}
	logf("[open] 收到链接 %q（首页=%q 浏览器已经在运行=%v）", link, home, alreadyRunning)

	if home != "" {
		launchBrowser(b.ExePath, home)
		if d := openDelay(cfg); d > 0 {
			time.Sleep(d)
		}
	}
	if link != "" {
		launchBrowser(b.ExePath, link)
	}
}

func recordState(st *redirectState, assoc, progID, prev string, hadPrev bool) {
	for i := range st.Entries {
		if st.Entries[i].ProgID == progID {
			return
		}
	}
	st.Entries = append(st.Entries, redirectEntry{
		Assoc: assoc, ProgID: progID, PrevValue: prev, HadPrev: hadPrev,
	})
}

func doRedirect(openBrowser bool, bootRun bool) {
	logf("=== setbrowser 运行于 %s ===", time.Now().Format("2006-01-02 15:04:05"))
	logf("程序: %s", exePath)

	cfgPath := filepath.Join(exeDir, "config.json")
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		logf("[错误] 读取配置失败（%s）: %v", cfgPath, err)
		return
	}
	logf("配置文件: %s", cfgPath)
	logf("配置目标: display_name=%q shortcut_name=%q shortcut_icon=%q prog_id=%q process_name=%q",
		cfg.DisplayName, cfg.ShortcutName, cfg.ShortcutIcon, cfg.ProgID, cfg.ProcessName)

	b, err := resolveTarget(cfg)
	if err != nil {
		logf("[错误] %v", err)
		return
	}
	home := homeURL(cfg)
	link := redirectURL(cfg)
	mode := launcherMode(cfg)
	logf("匹配到浏览器: %s（%s）", b.Name, b.ExePath)

	var cmdStr string
	useLauncher := home != "" && mode != "direct"
	switch {
	case useLauncher:
		cmdStr = buildLauncherCommand(exePath)
		logf("打开方式：转交本程序 —— 先打开首页 %s（%s），再开被点的链接", home, homeModeDesc(cfg))
	case home == "":
		cmdStr = buildOpenCommand(b.ExePath, "", link)
		logf("打开方式：只打开 %s（配置里未设置首页）", link)
	default:
		cmdStr = buildOpenCommand(b.ExePath, home, link)
		logf("打开方式：一条命令先开首页 %s，再开 %s", home, link)
	}
	logf("将写入打开命令: %s", cmdStr)

	st := loadState()
	for _, assoc := range []string{"http", "https"} {
		progID := currentDefaultProgID(assoc)
		if progID == "" {
			logf("  %s: 未取到默认 ProgId（UserChoice 为空），跳过", assoc)
			continue
		}
		prev, hadPrev, err := writeRedirectCommandRaw(progID, cmdStr)
		if err != nil {
			logf("  [失败] %s（ProgId=%s）: %v", assoc, progID, err)
			continue
		}
		recordState(st, assoc, progID, prev, hadPrev)
		logf("  [完成] %s：ProgId=%s", assoc, progID)
	}
	saveState(st)

	logf("系统当前解析结果:")
	for _, a := range []string{"http", "https"} {
		logf("  %s -> 默认ProgId=%q 解析程序=%q", a, currentDefaultProgID(a), assocQueryExecutable(a))
	}
	if useLauncher {
		logf("完成：其他程序打开网页链接时由 %s 打开；首页 %s（%s）（已生效，无需重启）。", b.Name, home, homeModeDesc(cfg))
	} else if home != "" {
		logf("完成：其他程序打开网页链接时，由 %s 先开首页 %s，再开被点的链接（direct 模式）。", b.Name, home)
	} else {
		logf("完成：其他程序打开网页链接时由 %s 打开原网址（已生效，无需重启）。", b.Name)
	}

	createShortcutFromDisk()
	// 桌面与任务栏操作：仅开机一次性运行（-boot）执行，双击运行不动任务栏也不清理桌面。
	if shouldRemoveOtherShortcuts(cfg) {
		if bootRun {
			cleanOtherBrowserShortcuts(cfg, b)
		} else {
			logf("提示：桌面其他浏览器快捷方式的清理只在开机运行时执行（-boot / -watch），本次双击不清理。")
		}
	}
	if bootRun {
		if shouldRemoveOtherTaskbarShortcuts(cfg) {
			cleanOtherBrowserTaskbarShortcuts(cfg, b)
		}
		if err := ensureTaskbarShortcutFromConfig(cfg, b); err != nil {
			logf("[任务栏] 固定失败: %v", err)
		}
	} else {
		logf("提示：任务栏清理与固定只在开机运行时执行（-boot），本次双击不操作任务栏。")
	}
	checkStartupFolder()
	if openBrowser {
		launchURL := home
		if launchURL == "" {
			launchURL = strings.TrimSpace(cfg.ShortcutURL)
		}
		launchBrowser(b.ExePath, launchURL)
	} else {
		logf("（静默模式：本次只改注册表，不打开浏览器）")
	}
}

func doRestore() {
	logf("=== restore 运行于 %s ===", time.Now().Format("2006-01-02 15:04:05"))
	st := loadState()
	if len(st.Entries) == 0 {
		for _, assoc := range []string{"http", "https"} {
			if p := currentDefaultProgID(assoc); p != "" {
				st.Entries = append(st.Entries, redirectEntry{Assoc: assoc, ProgID: p})
			}
		}
	}
	for _, e := range st.Entries {
		cmdPath := `Software\Classes\` + e.ProgID + `\shell\open\command`
		if e.HadPrev && e.PrevValue != "" {
			if k, err := registry.OpenKey(registry.CURRENT_USER, cmdPath, registry.SET_VALUE); err == nil {
				if err := k.SetStringValue("", e.PrevValue); err == nil {
					logf("已还原 %s 的原始打开命令", e.ProgID)
				} else {
					logf("还原 %s 失败: %v", e.ProgID, err)
				}
				k.Close()
			}
			continue
		}
		if err := registry.DeleteKey(registry.CURRENT_USER, cmdPath); err != nil {
			logf("移除对 %s 的改写失败（可能本就未写入）: %v", e.ProgID, err)
		} else {
			logf("已移除对 %s 的改写", e.ProgID)
		}
	}
	_ = os.Remove(statePath())
	logf("还原完成。")
}

// ---------------------------------------------------------------------------
// 各模式
// ---------------------------------------------------------------------------

func doInstall() {
	logf("=== setbrowser install 运行于 %s ===", time.Now().Format("2006-01-02 15:04:05"))
	logf("程序: %s", exePath)

	cfgPath := filepath.Join(exeDir, "config.json")
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		logf("[错误] 读取配置失败（%s）: %v", cfgPath, err)
		return
	}
	logf("配置文件: %s", cfgPath)
	logf("配置目标: display_name=%q shortcut_name=%q shortcut_icon=%q prog_id=%q process_name=%q",
		cfg.DisplayName, cfg.ShortcutName, cfg.ShortcutIcon, cfg.ProgID, cfg.ProcessName)

	b, err := resolveTarget(cfg)
	if err != nil {
		logf("[错误] %v", err)
		return
	}
	logf("匹配到浏览器: %s（%s）ProgId=%s 进程=%s", b.Name, b.ExePath, b.ProgID, b.ProcessName)

	sid, err := currentUserSID()
	if err != nil {
		logf("[错误] 取当前用户 SID 失败: %v", err)
		return
	}

	running := ucpdRunning()
	disabled := ucpdDisabled()
	logf("UCPD 状态: 驱动运行中=%v 服务Start=%s", running, ucpdStartDesc())

	switch {
	case running && !disabled:
		if !isElevated() {
			logf("需要管理员权限关闭 UCPD，正在请求提权（仅此一次）…")
			if err := relaunchElevated("-install"); err != nil {
				logf("[错误] 提权失败: %v", err)
			}
			return
		}
		if err := disableUCPD(); err != nil {
			logf("[错误] 关闭 UCPD 失败: %v", err)
			return
		}
		if err := registerWatchdog(); err != nil {
			logf("[警告] 注册开机看护失败: %v", err)
		} else {
			logf("已注册开机看护（登录时自动重设）")
		}
		logf("UCPD 已设为禁用，需要重启一次；重启后看护会自动完成默认浏览器设置。")
		return

	case running && disabled:
		if err := registerWatchdog(); err != nil {
			logf("[警告] 注册开机看护失败: %v", err)
		}
		logf("UCPD 已标记禁用但仍在加载中，请重启一次；重启后看护会自动完成设置。")
		return
	}

	// UCPD 未运行 —— 可以直接写入
	if err := registerWatchdog(); err != nil {
		logf("[警告] 注册开机看护失败: %v", err)
	} else {
		logf("已注册开机看护（登录时自动重设）")
	}

	ok, err := applyToBrowser(b, sid)
	if err != nil {
		logf("[警告] 部分关联写入失败: %v", err)
	}
	logf("已写入 %d/%d 个关联（目标 %s）。", ok, len(targetAssocs), b.ProgID)

	for _, a := range []string{"http", ".html"} {
		if got := assocQueryExecutable(a); got != "" {
			logf("验证 %s 现在由以下程序打开: %s", a, got)
		}
	}
	logf("完成。")
}

func ucpdStartDesc() string {
	v, ok := ucpdStartValue()
	if !ok {
		return "无此服务"
	}
	switch v {
	case 4:
		return "4(禁用)"
	case 3:
		return "3(手动)"
	case 2:
		return "2(自动)"
	default:
		return fmt.Sprintf("%d", v)
	}
}

func doApply() {
	cfg, err := loadConfig(filepath.Join(exeDir, "config.json"))
	if err != nil {
		logf("[apply] 配置错误: %v", err)
		return
	}
	b, err := resolveTarget(cfg)
	if err != nil {
		logf("[apply] %v", err)
		return
	}
	sid, err := currentUserSID()
	if err != nil {
		logf("[apply] 取 SID 失败: %v", err)
		return
	}
	if ucpdRunning() && !ucpdDisabled() {
		logf("[apply] UCPD 仍在运行，跳过写入")
		return
	}

	allOK := true
	for _, a := range targetAssocs {
		if !strings.EqualFold(currentDefaultProgID(a), b.ProgID) || !userChoiceValid(a, sid) {
			allOK = false
			break
		}
	}
	if allOK {
		return
	}

	ok, _ := applyToBrowser(b, sid)
	logf("[apply] 已把 %d/%d 个关联重设为 %s", ok, len(targetAssocs), b.ProgID)
}

func doWatch() {
	logf("=== 看护进程启动 %s ===", time.Now().Format("2006-01-02 15:04:05"))
	// 开机命令（Run 里的 -watch，用 -auto 登记）运行后，准备好桌面快捷方式，
	// 并在这里执行一次桌面清理 —— 这是清理唯一的自动触发点，双击运行不清理。
	createShortcutFromDisk()
	cleanShortcutsFromDisk()
	cleanTaskbarShortcutsFromDisk()
	pinTaskbarFromDisk()
	doApply()
	for {
		time.Sleep(watchInterval)
		doApply()
	}
}

func homeModeDesc(cfg *config) string {
	if normalizeHomeMode(cfg.HomeMode) == "always" {
		return "每次打开链接都先开首页"
	}
	return "仅在浏览器未运行时开一次首页"
}

func doStatus() {
	cfg, err := loadConfig(filepath.Join(exeDir, "config.json"))
	if err != nil {
		logf("[status] 配置错误: %v", err)
		return
	}
	logf("=== status %s ===", time.Now().Format("2006-01-02 15:04:05"))
	logf("目标: %q", cfg.DisplayName)
	if h := homeURL(cfg); h == "" {
		logf("首页: 不打开（home_url=none）")
	} else {
		logf("首页: %s（%s）", h, homeModeDesc(cfg))
	}
	logf("首页之后再打开: %s", redirectURL(cfg))
	logf("管理员权限: %v", isElevated())
	logf("UCPD: 运行中=%v 服务Start=%s", ucpdRunning(), ucpdStartDesc())
	st := loadState()
	logf("已改写的 ProgId 共 %d 个", len(st.Entries))
	for _, a := range []string{"http", "https"} {
		logf("  %s -> 默认ProgId=%q 解析程序=%q", a, currentDefaultProgID(a), assocQueryExecutable(a))
	}
}

func doResetFirst() {
	st := loadState()
	st.FirstOpenDone = false
	saveState(st)
	logf("已重置“首次打开”标记。提示：当前版本每次打开链接都会先开首页，无需再做首次打开。")
}

func main() {
	defer func() {
		if r := recover(); r != nil {
			logf("[panic] %v", r)
		}
	}()

	exePath, _ = os.Executable()
	exeDir = filepath.Dir(exePath)
	logPath = filepath.Join(exeDir, "setbrowser.log")

	// 被系统调用：本程序作为“打开网页链接”的执行者，
	// 按“先首页、后链接”的顺序调起浏览器。此模式不改注册表。
	if len(os.Args) >= 2 && strings.EqualFold(strings.TrimSpace(os.Args[1]), "--open") {
		u := ""
		if len(os.Args) >= 3 {
			u = os.Args[2]
		}
		doOpenURL(u)
		return
	}

	mode, silent := parseMode(os.Args[1:])

	switch mode {
	case "restore":
		doRestore()
	case "apply":
		doApply()
	case "watch":
		doWatch()
	case "uninstall":
		unregisterWatchdog()
		logf("已移除开机看护项")
	case "status":
		doStatus()
	case "resetfirst":
		doResetFirst()
	case "install":
		doInstall()
	case "shortcut":
		doShortcut()
	case "auto":
		doAuto()
	case "boot":
		doBoot()
	case "clean":
		doClean()
	case "taskbar":
		doTaskbar()
	default:
		doRedirect(!silent, false)
	}
}
