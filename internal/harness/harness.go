// Package harness 实现工程化外壳：checkpoint（断点）+ trace（追踪）+ 恢复。
package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"zzhjarvis/internal/event"
	"zzhjarvis/internal/state"
)

// CheckpointData 是 checkpoint.json 的结构（light 模式：摘要 + 工作区清单 + 可恢复快照）。
type CheckpointData struct {
	Mode              string           `json:"mode"`
	Status            string           `json:"status"`
	Workspace         string           `json:"workspace"`
	LatestNode        string           `json:"latest_node"`
	Task              string           `json:"task"`
	Attempts          int              `json:"attempts"`
	Summary           string           `json:"summary"`
	StateSnapshot     state.GraphState `json:"state_snapshot,omitempty"`
	WorkspaceManifest []string         `json:"workspace_manifest"`
	ResumeCommand     string           `json:"resume_command"`
	UpdatedAt         string           `json:"updated_at"`
}

// SaveCheckpoint 在安全点保存 checkpoint：JSON + RECOVERY.md
// 保存断点
func SaveCheckpoint(rt *state.Runtime, st *state.GraphState, status, latestNode string, w event.Writer) {
	if rt == nil || rt.CheckpointMode == "off" {
		return
	}
	dir := state.RuntimeDir(rt.Workspace, "checkpoints")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	data := CheckpointData{
		Mode:              rt.CheckpointMode,
		Status:            status,
		Workspace:         rt.Workspace,
		LatestNode:        latestNode,
		Task:              st.Task,
		Attempts:          st.Attempts,
		Summary:           st.FinalAnswer,
		WorkspaceManifest: workspaceManifest(rt.Workspace),
		ResumeCommand:     fmt.Sprintf("zzhjarvis --resume %s \"%s\"", rt.Workspace, st.Task),
		UpdatedAt:         time.Now().Format(time.RFC3339),
	}
	// light 模式也保存一份轻量状态快照，便于恢复
	snapshot := *st
	snapshot.Runtime = nil
	if len(snapshot.Messages) > 8 {
		snapshot.Messages = snapshot.Messages[len(snapshot.Messages)-8:]
	}
	data.StateSnapshot = snapshot
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "checkpoint.json"), raw, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "RECOVERY.md"), []byte(renderRecovery(data)), 0o644)
	event.EmitCustom(w, map[string]any{
		"type": "checkpoint_saved", "mode": rt.CheckpointMode, "status": status, "latest_node": latestNode,
	})
}

// LoadResumeInputs 从 checkpoint.json 恢复状态字段。
func LoadResumeInputs(rt *state.Runtime) (*state.GraphState, error) {
	path := state.RuntimeDir(rt.Workspace, "checkpoints", "checkpoint.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("no checkpoint found in %s: %w", rt.Workspace, err)
	}
	var data CheckpointData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("invalid checkpoint: %w", err)
	}
	st := data.StateSnapshot
	st.Runtime = rt
	st.ContextNextNode = "verifier"
	return &st, nil
}

// 遍历工作区，收集所有文件的相对路径，排序返回
func workspaceManifest(ws string) []string {
	var files []string
	_ = filepath.Walk(ws, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		//info.Isdir():判断是不是文件夹，如果是，不加入文件列表
		rel, _ := filepath.Rel(ws, p)
		files = append(files, rel)
		return nil
	})
	sort.Strings(files)
	return files
}

// 拼装恢复说明文档
func renderRecovery(d CheckpointData) string {
	var b strings.Builder
	b.WriteString("# RECOVERY\n\n")
	b.WriteString("This checkpoint was created by Zzhjarvis Go so you can continue interrupted work.\n\n")
	b.WriteString(fmt.Sprintf("- Status: %s\n", d.Status))
	b.WriteString(fmt.Sprintf("- Latest node: %s\n", d.LatestNode))
	b.WriteString(fmt.Sprintf("- Attempts: %d\n", d.Attempts))
	b.WriteString(fmt.Sprintf("- Updated: %s\n", d.UpdatedAt))
	b.WriteString(fmt.Sprintf("- Workspace: %s\n\n", d.Workspace))
	if d.Task != "" {
		b.WriteString("## Task\n\n" + d.Task + "\n\n")
	}
	s := d.StateSnapshot
	if s.PlanSummary != "" {
		b.WriteString("## Plan\n\n" + s.PlanSummary + "\n\n")
	}
	if len(s.Todos) > 0 {
		b.WriteString("## Todos\n\n")
		for _, t := range s.Todos {
			b.WriteString(fmt.Sprintf("- [%s] %s\n", t.Status, t.Content))
		}
		b.WriteString("\n")
	}
	if len(s.AcceptanceCriteria) > 0 {
		b.WriteString("## Acceptance Criteria\n\n")
		for _, c := range s.AcceptanceCriteria {
			b.WriteString("- " + c + "\n")
		}
		b.WriteString("\n")
	}
	if len(s.Sources) > 0 {
		b.WriteString("## Sources\n\n")
		for _, src := range s.Sources {
			b.WriteString(fmt.Sprintf("- %s <%s>\n", src.Title, src.URL))
		}
		b.WriteString("\n")
	}
	if s.HistorySummary != "" {
		b.WriteString("## History Summary\n\n" + s.HistorySummary + "\n\n")
	}
	b.WriteString("## How to resume\n\n```\n" + d.ResumeCommand + "\n```\n")
	return b.String()
}

// ---- Trace ----

// TraceRecorder 记录本次运行的全部事件
type TraceRecorder struct {
	Events  []map[string]any
	Counts  map[string]int
	Start   time.Time
	TraceID string
}

// NewTraceRecorder 创建追踪器。
func NewTraceRecorder(task string) *TraceRecorder {
	return &TraceRecorder{
		Events:  nil,
		Counts:  map[string]int{},
		Start:   time.Now(),
		TraceID: "trace-" + state.NewShortID(),
	}
}

// Record 记录一个事件。
func (t *TraceRecorder) Record(ev event.Event) {
	if t == nil {
		return
	}
	entry := map[string]any{
		"seq":       len(t.Events) + 1,
		"type":      ev.Type,
		"timestamp": time.Now().Format(time.RFC3339Nano),
		"event":     ev.Payload,
	}
	t.Events = append(t.Events, entry)
	if ev.Type == "custom_event" {
		if p, ok := ev.Payload.(map[string]any); ok {
			if typ, ok := p["type"].(string); ok {
				t.Counts[typ]++
			}
		}
	}
}

// Finish 落盘：events.jsonl + summary.json + timeline.md，并发出 trace_summary 事件。
func (t *TraceRecorder) Finish(rt *state.Runtime, status string, finalAnswer string, w event.Writer) {
	if t == nil || rt == nil {
		return
	}
	dir := state.RuntimeDir(rt.Workspace, "traces", t.TraceID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	var jsonl strings.Builder
	for _, e := range t.Events {
		raw, _ := json.Marshal(e)
		jsonl.Write(raw)
		jsonl.WriteString("\n")
	}
	_ = os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(jsonl.String()), 0o644)

	summary := map[string]any{
		"trace_id":          t.TraceID,
		"status":            status,
		"started_at":        t.Start.Format(time.RFC3339),
		"finished_at":       time.Now().Format(time.RFC3339),
		"event_count":       len(t.Events),
		"node_visits":       t.Counts,
		"tool_calls":        t.Counts["tool_call"],
		"failed_tool_calls": t.Counts["tool_result"] - t.Counts["tool_call"],
		"final_answer":      finalAnswer,
	}
	raw, _ := json.MarshalIndent(summary, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "summary.json"), raw, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "timeline.md"), []byte(renderTimeline(t, status)), 0o644)

	event.EmitCustom(w, map[string]any{
		"type":        "trace_summary",
		"trace_id":    t.TraceID,
		"status":      status,
		"trace_dir":   dir,
		"node_visits": t.Counts,
		"tool_calls":  t.Counts["tool_call"],
	})
}

// 把事件列表渲染成markdown时间线，就是timeline.md的内容
func renderTimeline(t *TraceRecorder, status string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# Timeline (%s)\n\n", t.TraceID))
	for _, e := range t.Events {
		typ := fmt.Sprintf("%v", e["type"])
		label := typ
		if p, ok := e["event"].(map[string]any); ok {
			if inner, ok := p["type"].(string); ok {
				label = typ + "/" + inner
			}
		}
		b.WriteString(fmt.Sprintf("%d. [%s] %s\n", e["seq"], e["timestamp"], label))
	}
	b.WriteString(fmt.Sprintf("\nStatus: %s\n", status))
	return b.String()
}

/*## 最终生成出来长这样（示例）

```
# Timeline (trace-abc123)

1. [2026-11-06 21:50:00] start
2. [2026-11-06 21:50:02] custom_event/handoff
3. [2026-11-06 21:50:05] custom_event/board updated

Status: running
```

## 结合你项目的大白话总结

TraceRecorder 负责收集所有 `emit` 发出的事件，
这个 `renderTimeline` 就是**把收集好的事件，整理成一条清晰的执行时间线，给人看日志**。
*/
