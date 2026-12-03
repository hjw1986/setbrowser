// 浏览器可执行文件的“全盘扫描”兜底。
//
// 网吧、机房、连锁分店的机器上，浏览器常是绿色版 / 便携版，各自解压在不同盘符
// 与目录（例如这家在 G:\通用工具\谷歌浏览器\win10，那家在 Y:\软件\google\chrome），
// 系统注册表里也查不到。此时按“盘符 + 限定深度”扫描，找出 chrome.exe 这类可执行
// 文件，作为最后的兜底手段。
//
// 该文件与平台无关，便于在任意系统上跑单元测试；盘符枚举在 drives_windows.go。
package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// defaultScanDepth 是从盘符根向下遍历的默认层数（根目录为第 0 层）。
	defaultScanDepth = 4
	// defaultScanTimeoutSec 是一次全盘扫描的时间上限（秒）。
	defaultScanTimeoutSec = 30
)

// scanSkipDirNames 是扫描时直接跳过的系统目录，避免噪音与无谓耗时。
var scanSkipDirNames = map[string]bool{
	"windows":                   true,
	"$recycle.bin":              true,
	"system volume information": true,
	"recovery":                  true,
	"perflogs":                  true,
	"msocache":                  true,
	"documents and settings":    true,
	"$windows.~bt":              true,
	"$windows.~ws":              true,
	"config.msi":                true,
}

// quickRelDirs 是标准安装时最可能出现的高概率相对目录。先点检这些，命中就提前
// 返回，免得常规情况下还要把整盘遍历一遍。
var quickRelDirs = [][]string{
	{"Program Files", "Google", "Chrome", "Application"},
	{"Program Files (x86)", "Google", "Chrome", "Application"},
	{"Program Files", "Google", "Chrome Beta", "Application"},
	{"Program Files", "Google", "Chrome Dev", "Application"},
	{"Program Files", "Google", "Chrome SxS", "Application"},
	{"Google", "Chrome", "Application"},
	{"Program Files", "Microsoft", "Edge", "Application"},
	{"Program Files (x86)", "Microsoft", "Edge", "Application"},
}

// scanHit 是一次扫描命中：路径、相对根的深度、打分。
type scanHit struct {
	Path  string
	Depth int
	Score int
}

// extractListField 是“JSON 解析失败”时的兜底列表抽取：既接受 ["a","b"] 这样的
// JSON 数组，也接受 "a,b" / "a;b" 这样的分隔字符串。仅用于兜底读取。
func extractListField(raw, key string) []string {
	reArr := regexp.MustCompile(`["“]?` + regexp.QuoteMeta(key) + `["”]?\s*[:：]\s*\[([^\]]*)\]`)
	if m := reArr.FindStringSubmatch(raw); m != nil {
		var out []string
		for _, part := range strings.Split(m[1], ",") {
			part = strings.Trim(strings.TrimSpace(part), `"'“”`)
			if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	reVal := regexp.MustCompile(`["“]?` + regexp.QuoteMeta(key) + `["”]?\s*[:：]\s*["“]?([^"”\r\n,}]+)`)
	if m := reVal.FindStringSubmatch(raw); m != nil {
		var out []string
		for _, part := range strings.FieldsFunc(m[1], func(r rune) bool {
			return r == ',' || r == ';' || r == '，' || r == '；'
		}) {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
		return out
	}
	return nil
}

// filterExeNames 把“关键词 + 显式指定的可执行文件名 + 进程名”整理成候选文件名集合，
// 统一小写并补上 .exe。只保留像可执行文件名的 ASCII 词，避免中文词混进来。
func filterExeNames(keywords, explicit []string, processName string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			return
		}
		if !strings.HasSuffix(s, ".exe") {
			s += ".exe"
		}
		if !isLikelyExeName(s) || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, n := range explicit {
		add(n)
	}
	add(processName)
	for _, kw := range keywords {
		add(kw)
	}
	return out
}

// isLikelyExeName 判断一个词能不能当可执行文件名：以 .exe 结尾，主体是 ASCII 字母、
// 数字与 . _ -，长度 2..28，且不是 browser / exe 这类通用词。
func isLikelyExeName(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	if !strings.HasSuffix(low, ".exe") {
		return false
	}
	base := strings.TrimSuffix(low, ".exe")
	if len(base) < 2 || len(base) > 28 {
		return false
	}
	for _, r := range base {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') &&
			r != '.' && r != '_' && r != '-' {
			return false
		}
	}
	switch base {
	case "browser", "exe", "app", "application":
		return false
	}
	return true
}

// findExeUnderRoots 在若干根目录下查找文件名属于 wantNames 的可执行文件。
// maxDepth 限制从根目录向下遍历的层数（根目录自身为第 0 层，其直接子目录为第 1 层）。
// 到达 deadline 后停止遍历，返回已收集到的最优结果。
func findExeUnderRoots(roots, wantNames []string, maxDepth int, deadline time.Time) (string, bool) {
	wantSet := map[string]bool{}
	for _, n := range wantNames {
		n = strings.ToLower(strings.TrimSpace(n))
		if n != "" {
			wantSet[n] = true
		}
	}
	if len(wantSet) == 0 {
		return "", false
	}
	if maxDepth < 0 {
		maxDepth = 0
	}

	var want []string
	for n := range wantSet {
		want = append(want, n)
	}
	sort.Strings(want)

	var rootsClean []string
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r != "" {
			rootsClean = append(rootsClean, r)
		}
	}

	// 一、先点检高概率的标准安装目录，命中即返回。
	if !deadline.IsZero() && time.Now().After(deadline) {
		return "", false
	}
	for _, root := range rootsClean {
		for _, rel := range quickRelDirs {
			dir := filepath.Join(append([]string{root}, rel...)...)
			for _, name := range want {
				p := filepath.Join(dir, name)
				if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
					return p, true
				}
			}
		}
	}

	// 二、再按限定深度遍历各根目录。
	var hits []scanHit
	seenDir := map[string]bool{}
	type item struct {
		dir   string
		depth int
	}
outer:
	for _, root := range rootsClean {
		if st, err := os.Stat(root); err != nil || !st.IsDir() {
			continue
		}
		queue := []item{{root, 0}}
		for len(queue) > 0 {
			if !deadline.IsZero() && time.Now().After(deadline) {
				break outer
			}
			cur := queue[0]
			queue = queue[1:]
			key := strings.ToLower(cur.dir)
			if seenDir[key] {
				continue
			}
			seenDir[key] = true

			ents, err := os.ReadDir(cur.dir)
			if err != nil {
				continue
			}
			for _, e := range ents {
				name := e.Name()
				full := filepath.Join(cur.dir, name)
				if e.IsDir() {
					if cur.depth >= maxDepth {
						continue
					}
					if scanSkipDirNames[strings.ToLower(name)] {
						continue
					}
					queue = append(queue, item{full, cur.depth + 1})
					continue
				}
				if !wantSet[strings.ToLower(name)] {
					continue
				}
				hits = append(hits, scanHit{
					Path:  full,
					Depth: cur.depth,
					Score: scoreScanHit(full, cur.depth),
				})
			}
		}
	}

	if len(hits) == 0 {
		return "", false
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].Depth != hits[j].Depth {
			return hits[i].Depth < hits[j].Depth
		}
		return len(hits[i].Path) < len(hits[j].Path)
	})
	return hits[0].Path, true
}

// scoreScanHit 给命中结果打分：路径越像浏览器的正规安装目录分越高，层级越深分越低。
func scoreScanHit(path string, depth int) int {
	low := strings.ToLower(path)
	score := 0
	switch {
	case strings.Contains(low, `\google\chrome\application\`):
		score += 100
	case strings.Contains(low, `\google\chrome\`):
		score += 70
	case strings.Contains(low, `\google\`):
		score += 50
	case strings.Contains(low, "google"):
		score += 35
	}
	switch {
	case strings.Contains(low, `\microsoft\edge\application\`):
		score += 100
	case strings.Contains(low, "edge"):
		score += 35
	}
	if strings.Contains(low, "chrome") {
		score += 15
	}
	if strings.Contains(path, "谷歌") || strings.Contains(path, "浏览器") {
		score += 20
	}
	return score - depth*5
}
