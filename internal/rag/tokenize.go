package rag

import (
	"strings"
	"unicode"
)

// Tokenize 把文本切成检索词项：中文取单字 + 相邻双字，英文/数字按连续片段取词并小写。
// query 与 doc 必须走同一个函数，否则 df 统计和查询不在一个词表里，分数恒为 0。
func Tokenize(s string) []string {
	var out []string
	var latin strings.Builder
	var han []rune

	flushLatin := func() {
		if latin.Len() == 0 {
			return
		}
		w := strings.ToLower(latin.String())
		latin.Reset()
		if len(w) >= 2 {
			out = append(out, w)
		}
	}
	flushHan := func() {
		for i, r := range han {
			out = append(out, string(r))
			if i+1 < len(han) {
				out = append(out, string(r)+string(han[i+1]))
			}
		}
		han = han[:0]
	}

	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			flushLatin()
			han = append(han, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushHan()
			latin.WriteRune(r)
		default:
			flushLatin()
			flushHan()
		}
	}
	flushLatin()
	flushHan()
	return out
}
