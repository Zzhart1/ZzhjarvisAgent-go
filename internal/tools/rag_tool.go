package tools

import (
	"math"

	"zzhjarvis/internal/event"
	"zzhjarvis/internal/state"
)

// KBSearchTool 让模型主动检索本地题解库。闭包捕获外层 rt。
func KBSearchTool(rt *state.Runtime) Tool {
	return Tool{
		Name:        "kb_search",
		Description: "检索本地题解库，返回相似题号与片段。召回为空时返回 ok=false，不要当作工具失败反复重试。",
		Properties: map[string]any{
			"query": map[string]any{"type": "string", "description": "检索关键词，例如：动态规划 最长上升子序列"},
			"top_k": map[string]any{"type": "integer", "description": "返回条数，默认 5"},
		},
		Required: []string{"query"},
		Run: func(args map[string]any, _ *state.Runtime, _ event.Writer) (map[string]any, error) {
			if rt == nil || rt.KB == nil {
				return map[string]any{"ok": false, "reason": "kb_index_not_loaded", "hint": "启动时加 -kb-index"}, nil
			}
			q := argString(args, "query")
			if q == "" {
				return map[string]any{"ok": false, "reason": "empty_query", "hint": "query 不能为空"}, nil
			}
			hits := rt.KB.Search(q, argInt(args, "top_k", 5))
			if len(hits) == 0 {
				return map[string]any{"ok": false, "reason": "no_match", "query": q, "hint": "换更具体的术语，去掉问句"}, nil
			}
			items := make([]map[string]any, 0, len(hits))
			for _, h := range hits {
				items = append(items, map[string]any{
					"problem": h.Problem,
					"title":   h.Title,
					"score":   math.Round(h.Score*1000) / 1000,
					"snippet": truncateRunes(h.Text, 200),
				})
			}
			return map[string]any{"ok": true, "query": q, "count": len(items), "items": items}, nil
		},
	}
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
