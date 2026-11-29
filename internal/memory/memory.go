// Package memory 实现分层记忆（对应 Python 版 core/memory.py）。
// 三层：规则层（不变的系统规则）+ 工作层（当前任务上下文）+ 历史层（可持久化的跨轮摘要）。
package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"zzhjarvis/internal/state"
)

// Layered 是某一节点视角下的分层记忆。
type Layered struct {
	Rules        map[string]any
	Working      map[string]any
	HistoryStore map[string]any
}

// RulesLayer 返回规则层（对所有节点/Agent 一致的固定约束）。
func RulesLayer() map[string]any {
	return map[string]any{
		"workspace":    "All work must be done inside the workspace. Every path is relative to it.",
		"read_first":   "You must read a file before you can modify it. Never overwrite unseen files.",
		"unix_cli":     "Use standard Unix-style commands; they are adapted automatically on Windows.",
		"todo":         "Keep the TODO.md board current. Mark items in_progress when working on them and completed when done.",
		"no_claims":    "Never claim a result is done until verification actually ran and passed.",
		"max_attempts": "The verifier may send the task back to the planner. Do not loop forever; respect max attempts.",
	}
}

// WorkingLayer 返回工作层：当前任务的全部上下文。
func WorkingLayer(st *state.GraphState) map[string]any {
	working := map[string]any{
		"task":                  st.Task,
		"plan_summary":          st.PlanSummary,
		"acceptance_criteria":   st.AcceptanceCriteria,
		"verification_commands": st.VerificationCommands,
		"todos":                 st.Todos,
		"sources":               st.Sources,
		"research_notes":        st.ResearchNotes,
		"attempts":              st.Attempts,
		"max_attempts":          st.MaxAttempts,
		"last_error":            st.LastError,
	}
	if st.CodeAgentSummary != "" {
		working["code_agent_summary"] = st.CodeAgentSummary
	}
	if st.VerifierSummary != "" {
		working["verifier_summary"] = st.VerifierSummary
	}
	return working
}

// HistoryStore 返回历史层：来自 NOTEPAD.md 与 HISTORY_SUMMARY.md 的持久化内容。
func HistoryStore(st *state.GraphState) map[string]any {
	store := map[string]any{}
	rt := st.Runtime
	if rt == nil {
		return store
	}
	notepad := readWorkspaceFile(rt, "NOTEPAD.md")
	if notepad != "" {
		store["notepad"] = notepad
	}
	if st.HistorySummary != "" {
		store["history_summary"] = st.HistorySummary
	}
	return store
}

//NOTEPAD.md：Agent随手记的笔记
//HISTORY_SUMMARY.md：Agent对历史工作的总结，便于后续工作参考

// Build 组装某个节点视角下的完整分层记忆。
func Build(st *state.GraphState) Layered {
	return Layered{
		Rules:        RulesLayer(),
		Working:      WorkingLayer(st),
		HistoryStore: HistoryStore(st),
	}
}

// Render 把分层记忆渲染为一段 system 文本（Go 版用纯文本拼装，替代 Python 的 memory_to_messages）。
func Render(l Layered) string {
	var b strings.Builder
	b.WriteString("## System Rules\n")
	for k, v := range l.Rules {
		b.WriteString(fmt.Sprintf("- %s: %v\n", k, v))
	}
	b.WriteString("\n## Current Task Context\n")
	for k, v := range l.Working {
		if vv, ok := v.([]state.TodoItem); ok {
			b.WriteString(fmt.Sprintf("- %s:\n", k))
			for _, t := range vv {
				b.WriteString(fmt.Sprintf("  - [%s] %s (%s)\n", t.Status, t.Content, t.ID))
			}
			continue
		}
		if vv, ok := v.([]state.SourceItem); ok {
			b.WriteString(fmt.Sprintf("- %s:\n", k))
			for _, s := range vv {
				b.WriteString(fmt.Sprintf("  - %s <%s>\n", s.Title, s.URL))
			}
			continue
		}
		b.WriteString(fmt.Sprintf("- %s: %v\n", k, v))
	}
	if len(l.HistoryStore) > 0 {
		b.WriteString("\n## Persistent Memory\n")
		if n, ok := l.HistoryStore["notepad"].(string); ok && n != "" {
			b.WriteString("- NOTEPAD.md:\n" + n + "\n")
		}
		if h, ok := l.HistoryStore["history_summary"].(string); ok && h != "" {
			b.WriteString("- HISTORY_SUMMARY.md:\n" + h + "\n")
		}
	}
	return b.String()
}

// ReadHistorySummary 读取 workspace 里的 HISTORY_SUMMARY.md。
func ReadHistorySummary(rt *state.Runtime) string {
	if rt == nil {
		return ""
	}
	return readWorkspaceFile(rt, "HISTORY_SUMMARY.md")
}

// PersistHistorySummary 把上下文压缩结果写入 HISTORY_SUMMARY.md。
func PersistHistorySummary(rt *state.Runtime, summary string) error {
	if rt == nil {
		return nil
	}
	path := filepath.Join(rt.Workspace, "HISTORY_SUMMARY.md")
	return os.WriteFile(path, []byte(summary), 0o644)
}

func readWorkspaceFile(rt *state.Runtime, name string) string {
	raw, err := os.ReadFile(filepath.Join(rt.Workspace, name))
	if err != nil {
		return ""
	}
	return string(raw)
}
