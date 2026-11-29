// 专门切Markdown文档
package rag

import (
	"fmt"
	"strings"
)

// Chunk 是切块结果。
type Chunk struct {
	ID      string
	Problem string
	Title   string
	Text    string
}

type section struct {
	title string
	body  []string
}

// Split 按「## / ### 小标题」切块；单块超过 max 字时按 max 滑窗、步长 max*3/4。
func Split(problem, raw string, max int) []Chunk {
	if max <= 0 {
		max = 800
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")

	var sections []section
	cur := section{title: problem}
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "## ") || strings.HasPrefix(t, "### ") {
			sections = append(sections, cur)
			cur = section{title: strings.TrimLeft(t, "# ")}
			continue
		}
		cur.body = append(cur.body, ln)
	}
	sections = append(sections, cur)

	var out []Chunk
	seq := 0
	for _, sec := range sections {
		text := strings.TrimSpace(strings.Join(sec.body, "\n"))
		if text == "" {
			continue
		}
		for _, piece := range window(text, max) {
			seq++
			out = append(out, Chunk{
				ID:      fmt.Sprintf("%s-%d", problem, seq),
				Problem: problem,
				Title:   sec.title,
				Text:    piece,
			})
		}
	}
	return out
}

// window 超长文本按 max 滑窗，步长 max*3/4，保证相邻块有重叠，答案落在边界也能被召回。
func window(text string, max int) []string {
	runes := []rune(text)
	if len(runes) <= max {
		return []string{text}
	}
	step := max * 3 / 4
	if step <= 0 {
		step = 1
	}
	var out []string
	for start := 0; start < len(runes); start += step {
		end := start + max
		if end > len(runes) {
			end = len(runes)
		}
		out = append(out, string(runes[start:end]))
		if end == len(runes) {
			break
		}
	}
	return out
}
