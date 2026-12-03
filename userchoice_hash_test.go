package main

import "testing"

// 期望值来自一份独立编写的 Python 参考实现（与 Go 版本各自从同一份 C 源码移植），
// 两者结果一致即说明移植本身没有笔误。
func TestGenerateUserChoiceHash(t *testing.T) {
	cases := []struct {
		assoc  string
		sid    string
		progID string
		ft     uint64
		want   string
	}{
		{"https", "S-1-5-21-1111111111-2222222222-3333333333-1001", "ChromeHTML", 133500000000000000, "+sqFtCAbh1U="},
		{"http", "S-1-5-21-1111111111-2222222222-3333333333-1001", "ChromeHTML", 133500000000000000, "74HNbTt+Rcg="},
		{".html", "S-1-5-21-457294888-1739231228-2927004214-1001", "QuarkHTM", 133700000000000000, "xXm97rpxllU="},
		{".htm", "S-1-5-21-457294888-1739231228-2927004214-1001", "QuarkHTM", 133700000000000000, "V1olsZkD7kg="},
		{"https", "S-1-5-21-0-0-0-500", "MSEdgeHTM", 133123456789012345, "d4y172092xI="},
	}
	for _, c := range cases {
		got := generateUserChoiceHash(c.assoc, c.sid, c.progID, c.ft)
		if got != c.want {
			t.Errorf("generateUserChoiceHash(%q, %q, %q, %d) = %q, want %q",
				c.assoc, c.sid, c.progID, c.ft, got, c.want)
		}
	}
}

func TestFloorFiletimeToMinute(t *testing.T) {
	// 133500000000000000 已经落在整分钟上，抹秒后应当不变。
	if got := floorFiletimeToMinute(133500000000000000); got != 133500000000000000 {
		t.Errorf("整分钟时间被改动: %d", got)
	}
	// 加 59.9999999 秒仍应回到同一分钟起点。
	if got := floorFiletimeToMinute(133500000000000000 + 599999999); got != 133500000000000000 {
		t.Errorf("同一分钟内的秒数未被抹掉: %d", got)
	}
	// 满 60 秒后应进位到下一分钟。
	if got := floorFiletimeToMinute(133500000000000000 + 600000000); got != 133500000000000000+600000000 {
		t.Errorf("满一分钟未正确进位: %d", got)
	}
}

func TestFormatUserChoiceStringIsLowercase(t *testing.T) {
	s := formatUserChoiceString(".HTML", "S-1-5-21-ABC", "QUARKHTM", 133500000000000000)
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			t.Fatalf("格式化结果未转小写: %q", s)
		}
	}
}
