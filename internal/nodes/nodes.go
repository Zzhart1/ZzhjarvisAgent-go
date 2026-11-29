// Package nodes 实现工作流全部图节点（对应 Python 版 graph/nodes.py）。
// 每个节点返回"下一个节点名"，由 workflow.RunComplex 的状态机驱动。
package nodes

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"zzhjarvis/internal/agents"
	"zzhjarvis/internal/event"
	"zzhjarvis/internal/loop"
	"zzhjarvis/internal/memory"
	"zzhjarvis/internal/provider"
	"zzhjarvis/internal/rag"
	"zzhjarvis/internal/state"
	"zzhjarvis/internal/tools"
)

// 各 Agent 的最大工具循环轮数（对应 Python 常量）。
const (
	PlannerMaxLoops   = 8
	VerifierMaxLoops  = 8
	SearchMaxLoops    = 4
	CodeMaxLoops      = 10
	MaxCompressions   = 2
)

// ---- 默认计划（对应 Python 的 DEFAULT_PLAN / AMIYA_DEMO_PLAN）----

// defaultPlan 返回通用默认计划。
func defaultPlan(task string) map[string]any {
	return map[string]any{
		"plan_summary":         "Break the task down, implement it inside the workspace, and verify the result.",
		"acceptance_criteria":  []string{"The requested deliverable exists and is correct"},
		"verification_commands": []string{},
		"todos": []string{
			"Break down the task into concrete steps",
			"Gather whatever information is needed",
			"Implement the solution in the workspace",
			"Verify the result",
		},
	}
}

// amiyaPlan 是官方演示任务（阿米娅 HTML 页）的默认计划。
func amiyaPlan() map[string]any {
	return map[string]any{
		"plan_summary": "Research Amiya from Arknights and build a polished standalone HTML fan page with a python-based verification check.",
		"acceptance_criteria": []string{
			"HTML file exists at workspace/amiya.html",
			"Contains 'Amiya' in the <title>",
			"Contains at least 2 external links",
			"No broken image references (all src attributes non-empty)",
		},
		"verification_commands": []string{
			`python -c "import re,pathlib; p=pathlib.Path('amiya.html'); assert p.exists(), 'missing'; t=p.read_text(); assert 'Amiya' in t, 'title'; assert len(re.findall(r'<a ', t))>=2, 'need >=2 links'; assert not re.findall(r'src=\"\"', t), 'broken src'; print('OK')"`,
		},
		"todos": []string{
			"Research Amiya's character (background, personality, role in Arknights)",
			"Design the HTML page structure (hero, profile, abilities, trivia, gallery)",
			"Gather image URLs for Amiya (official art or fan art with links)",
			"Write the HTML file with inline CSS",
			"Verify the page renders correctly with the python check command",
		},
	}
}

// isAmiyaTask 用关键词判断是否命中官方演示任务。
func isAmiyaTask(task string) bool {
	lower := strings.ToLower(task)
	for _, kw := range []string{"阿米娅", "amiya", "明日方舟"} {
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}

// ---- JSON 解析助手（对应 Python 的 _extract_json）----

var jsonObjectRe = regexp.MustCompile(`\{[\s\S]*?\}`)

// extractJSON 从模型文本里提取第一个合法的 JSON 对象（容忍 markdown 围栏）。
func extractJSON(text string) (map[string]any, error) {
	text = strings.TrimSpace(text)
	// 去掉 ```json ... ``` 围栏
	text = regexp.MustCompile("(?s)```(?:json)?\\s*(.*?)```").ReplaceAllString(text, "$1")
	start := strings.Index(text, "{")
	if start < 0 {
		return nil, fmt.Errorf("no JSON object found in output")
	}
	candidates := []string{}
	for _, m := range jsonObjectRe.FindAllString(text, -1) {
		candidates = append(candidates, m)
	}
	for _, c := range candidates {
		var out map[string]any
		if err := json.Unmarshal([]byte(c), &out); err == nil {
			return out, nil
		}
	}
	return nil, fmt.Errorf("found braces but no valid JSON object")
}

// estimateTokens 粗略估算上下文 token 数（Go 版没有 tiktoken，用 字符数/4 近似）。
func estimateTokens(st *state.GraphState) int {
	chars := 0
	for _, m := range st.Messages {
		chars += len(m.Content)
		for _, tc := range m.ToolCalls {
			chars += len(tc.Function.Name) + len(tc.Function.Arguments)
		}
	}
	for _, h := range st.Handoffs {
		chars += len(h.Instruction) + len(h.Result)
	}
	return chars / 4
}

// ---- 意图路由（对应 Python 的 intent_router 节点）----

// IntentRouterNode 判断任务是"闲聊"还是"工作流"。
func IntentRouterNode(ctx context.Context, client *provider.Client, st *state.GraphState, w event.Writer) string {
	system := "You classify whether a user request needs the coding-agent WORKFLOW or just a CHAT response.\n" +
		"Return STRICT JSON only:\n" +
		`{"route": "chat" | "workflow", "reason": "short explanation", "confidence": 0.0-1.0}` + "\n" +
		"Use 'workflow' for anything involving files, code, research, building, fixing, verifying, or a multi-step task. " +
		"Use 'chat' only for simple conversation, questions, or greetings."
	msgs := []provider.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: st.Task},
	}
	resp, err := client.Chat(ctx, msgs, nil)
	if err != nil {
		st.IntentRoute = "workflow"
		st.IntentReason = "router failed, defaulting to workflow"
		return "workflow"
	}
	parsed, err := extractJSON(resp.Content)
	if err != nil {
		st.IntentRoute = "workflow"
		st.IntentReason = "router output unparsable, defaulting to workflow"
		return "workflow"
	}
	route, _ := parsed["route"].(string)
	st.IntentRoute = route
	st.IntentReason, _ = parsed["reason"].(string)
	if c, ok := parsed["confidence"].(float64); ok {
		st.IntentConfidence = c
	}
	event.EmitCustom(w, map[string]any{
		"type": "intent_decision", "route": route, "reason": st.IntentReason, "confidence": st.IntentConfidence,
	})
	if route == "chat" {
		return "chat"
	}
	return "workflow"
}

// ChatResponderNode 走闲聊路径：无工具，直接回复。
func ChatResponderNode(ctx context.Context, client *provider.Client, st *state.GraphState, w event.Writer) string {
	system := "You are Zzhjarvis Go, a helpful assistant. Answer the user directly and concisely."
	msgs := []provider.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: st.Task},
	}
	resp, err := client.Chat(ctx, msgs, nil)
	if err != nil {
		st.ChatResponse = fmt.Sprintf("(error: %v)", err)
		st.FinalAnswer = st.ChatResponse
		event.EmitCustom(w, map[string]any{"type": "chat_response", "content": st.ChatResponse})
		return "final"
	}
	st.ChatResponse = resp.Content
	st.FinalAnswer = resp.Content
	event.EmitCustom(w, map[string]any{"type": "chat_response", "content": st.ChatResponse})
	return "final"
}

// ---- 主管与工具（对应 Python 的 _planner_input / _verifier_input / 主管工具）----

func plannerSystemPrompt() string {
	return "You are the PLANNER / supervisor agent of a coding system.\n" +
		"Your job is to drive the task to completion by:\n" +
		"1. Replacing the TODO board with todo_write (todos + acceptance criteria + verification commands + plan summary).\n" +
		"2. Delegating research to call_search_agent and implementation to call_code_agent, one instruction at a time.\n" +
		"3. Reviewing their results and deciding what to do next.\n" +
		"Include one acceptance criterion about delivery hygiene: the workspace root contains only the " +
		"deliverable plus TODO.md and NOTEPAD.md — no leftover helper scripts or dump files.\n" +
		"You coordinate; the specialists do the actual work. Keep your final message short and factual."
}

func verifierSystemPrompt() string {
	return "You are the VERIFIER agent of a coding system.\n" +
		"Your job is to check whether the completed work actually satisfies the acceptance criteria.\n" +
		"Rules:\n" +
		"- Use run_bash to execute the verification commands, file_read/grep/notepad_read to inspect the result.\n" +
		"- Do NOT modify any files.\n" +
		"- Check delivery hygiene too: the workspace root should contain only the deliverable plus TODO.md and " +
		"NOTEPAD.md. Leftover helper scripts or dump files (check_*.py, dump_*.txt, _*.py, *.out) that are not " +
		"the deliverable fail the check — report them so the planner can have them cleaned up.\n" +
		"- If something fails, figure out what is wrong so the planner can fix it.\n" +
		"Respond with STRICT JSON only:\n" +
		`{"passed": true|false, "reason": "why", "checks": [{"name": "...", "passed": true|false, "detail": "..."}], "recommended_next_instruction": "what the code agent should do next, or empty"}` + "\n" +
		"Do not wrap it in markdown."
}

func compressSystemPrompt() string {
	return "You summarize an ongoing agent conversation into a compact JSON context summary.\n" +
		"Return STRICT JSON only with exactly these keys:\n" +
		`task_summary, plan_summary, todos, acceptance_criteria, verification_commands, research_notes, sources, history_summary, latest_events` + "\n" +
		"Keep every key short but information-dense. Do not wrap it in markdown."
}

// callSearchAgentTool 主管的"派搜索专家"工具。
func callSearchAgentTool(ctx context.Context, client *provider.Client, st *state.GraphState) tools.Tool {
	return tools.Tool{
		Name:        "call_search_agent",
		Description: "Delegate a research task to the SEARCH specialist. Pass one clear instruction; you get back a research summary.",
		Properties: map[string]any{
			"instruction": map[string]any{"type": "string", "description": "What to research"},
		},
		Required: []string{"instruction"},
		Run: func(args map[string]any, rt *state.Runtime, w event.Writer) (map[string]any, error) {
			instruction := fmt.Sprintf("%v", args["instruction"])
			event.EmitCustom(w, map[string]any{"type": "handoff", "from": "planner", "to": "search_agent", "instruction": instruction})
			result, err := agents.RunSearchAgent(ctx, client, st, instruction, w, SearchMaxLoops)
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error()}, nil
			}
			st.Handoffs = append(st.Handoffs, state.AgentHandoff{FromAgent: "planner", ToAgent: "search_agent", Instruction: instruction, Result: result})
			if st.ResearchNotes == "" {
				st.ResearchNotes = result
			} else {
				st.ResearchNotes += "\n\n" + result
			}
			return map[string]any{"ok": true, "result": result}, nil
		},
	}
}

// callCodeAgentTool 主管的"派写码专家"工具。
func callCodeAgentTool(ctx context.Context, client *provider.Client, st *state.GraphState) tools.Tool {
	return tools.Tool{
		Name:        "call_code_agent",
		Description: "Delegate an implementation task to the CODE specialist. Pass one clear instruction; you get back a summary of what was done.",
		Properties: map[string]any{
			"instruction": map[string]any{"type": "string", "description": "What to implement"},
		},
		Required: []string{"instruction"},
		Run: func(args map[string]any, rt *state.Runtime, w event.Writer) (map[string]any, error) {
			instruction := fmt.Sprintf("%v", args["instruction"])
			event.EmitCustom(w, map[string]any{"type": "handoff", "from": "planner", "to": "code_agent", "instruction": instruction})
			result, err := agents.RunCodeAgent(ctx, client, st, instruction, w, CodeMaxLoops)
			if err != nil {
				return map[string]any{"ok": false, "error": err.Error()}, nil
			}
			st.Handoffs = append(st.Handoffs, state.AgentHandoff{FromAgent: "planner", ToAgent: "code_agent", Instruction: instruction, Result: result})
			st.CodeAgentSummary = result
			return map[string]any{"ok": true, "result": result}, nil
		},
	}
}

// applyPlan 把默认计划写进状态并持久化 TODO.md。
func applyPlan(st *state.GraphState, w event.Writer) {
	var plan map[string]any
	if isAmiyaTask(st.Task) {
		plan = amiyaPlan()
	} else {
		plan = defaultPlan(st.Task)
	}
	st.PlanSummary, _ = plan["plan_summary"].(string)
	st.AcceptanceCriteria = toStringSlice(plan["acceptance_criteria"])
	st.VerificationCommands = toStringSlice(plan["verification_commands"])
	st.Todos = tools.NormalizeTodosAny(plan["todos"])
	_ = tools.PersistTodos(st.Runtime, st)
	event.EmitCustom(w, map[string]any{
		"type": "plan_snapshot", "plan_summary": st.PlanSummary, "todos": st.Todos,
		"acceptance_criteria": st.AcceptanceCriteria, "verification_commands": st.VerificationCommands,
	})
	event.EmitCustom(w, map[string]any{"type": "todo_update", "plan_summary": st.PlanSummary, "todos": st.Todos})
}

func toStringSlice(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			out = append(out, fmt.Sprintf("%v", item))
		}
		return out
	}
	return nil
}

// ---- 五个核心节点 ----

// PlannerNode 主管节点：建 TODO 板 + 循环派专家。
func PlannerNode(ctx context.Context, client *provider.Client, st *state.GraphState, w event.Writer) string {
	if len(st.Todos) == 0 {
		applyPlan(st, w)
	}
	st.MemorySnapshot = map[string]any{"layers": []string{"rules", "working", "history"}}
	event.EmitCustom(w, map[string]any{"type": "memory_snapshot", "node": "planner"})

	if st.Runtime != nil && st.Runtime.KB != nil {
		st.Recall = recallFrom(st.Runtime.KB.Search(st.Task, 3))
	}

	system := plannerSystemPrompt()
	user := fmt.Sprintf("Task: %s\n\n%s", st.Task, memory.Render(memory.Build(st)))
	if len(st.Recall) > 0 {
		user += "\n\n参考资料（题号 / 片段 / 分数）：\n" + renderRecall(st.Recall)
	}
	msgs := []provider.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}
	toolList := []tools.Tool{
		tools.TodoWriteTool(st),
		tools.TodoUpdateTool(st),
		callSearchAgentTool(ctx, client, st),
		callCodeAgentTool(ctx, client, st),
	}
	updated, _, err := loop.ReActLoop(ctx, client, msgs, toolList, PlannerMaxLoops, st.Runtime, w, "planner")
	if err != nil {
		st.LastError = err.Error()
		st.Messages = append(st.Messages, msgs[1:]...)
	} else {
		st.Messages = updated
	}
	st.ContextNextNode = "verifier"
	event.EmitGraph(w, "planner", map[string]any{"next": st.ContextNextNode, "todos": len(st.Todos)})
	return "context_monitor"
}

// recallFrom 把 rag.Hit 转成可进 state/checkpoint 的 RecallItem。
func recallFrom(hits []rag.Hit) []state.RecallItem {
	out := make([]state.RecallItem, 0, len(hits))
	for _, h := range hits {
		out = append(out, state.RecallItem{
			ID: h.ID, Problem: h.Problem, Title: h.Title, Text: h.Text, Score: h.Score, Source: h.Source,
		})
	}
	return out
}

// renderRecall 每条限 300 字：三条完整题面会把上下文吃掉。
func renderRecall(items []state.RecallItem) string {
	var b strings.Builder
	for i, it := range items {
		b.WriteString(fmt.Sprintf("%d. [题%s · %s] 分数 %.3f\n%s\n\n",
			i+1, it.Problem, it.Title, it.Score, truncateStr(it.Text, 300)))
	}
	return b.String()
}

// ContextMonitorNode 上下文监控：token 超限则转压缩。
func ContextMonitorNode(st *state.GraphState, w event.Writer) string {
	st.ContextTokenCount = estimateTokens(st)
	if st.ContextTokenLimit <= 0 {
		st.ContextTokenLimit = 400000
	}
	st.ContextShouldCompress = st.ContextTokenCount > st.ContextTokenLimit
	event.EmitCustom(w, map[string]any{
		"type": "context_summary", "tokens": st.ContextTokenCount, "limit": st.ContextTokenLimit,
		"should_compress": st.ContextShouldCompress,
	})
	if st.ContextShouldCompress {
		event.EmitGraph(w, "context_monitor", map[string]any{"next": "context_compressor", "tokens": st.ContextTokenCount})
		return "context_compressor"
	}
	event.EmitGraph(w, "context_monitor", map[string]any{"next": st.ContextNextNode, "tokens": st.ContextTokenCount})
	return st.ContextNextNode
}

// ContextCompressorNode 上下文压缩：模型生成 JSON 摘要，替换消息历史。
func ContextCompressorNode(ctx context.Context, client *provider.Client, st *state.GraphState, w event.Writer) string {
	if st.Metadata == nil {
		st.Metadata = map[string]any{}
	}
	compressions := 0
	if v, ok := st.Metadata["compression_count"].(float64); ok {
		compressions = int(v)
	}
	if compressions >= MaxCompressions {
		event.EmitGraph(w, "context_compressor", map[string]any{"skipped": "max compressions reached"})
		return "verifier"
	}
	before := st.ContextTokenCount
	rendered := memory.Render(memory.Build(st))
	msgs := []provider.Message{
		{Role: "system", Content: compressSystemPrompt()},
		{Role: "user", Content: "Summarize this agent conversation.\n\nContext:\n" + rendered + "\n\nRecent messages:\n" + renderRecentMessages(st)},
	}
	var summaryText string
	resp, err := client.Chat(ctx, msgs, nil)
	if err == nil {
		if parsed, perr := extractJSON(resp.Content); perr == nil {
			summaryText = renderSummaryJSON(parsed)
			st.ContextSummary = summaryText
			st.HistorySummary = summaryText
		}
	}
	// 模型失败时的降级：只保留系统消息 + 摘要文本
	if summaryText == "" {
		summaryText = fmt.Sprintf("Task: %s\nPlan: %s\nTodos: %d items (completed %d)\nLast error: %s",
			st.Task, st.PlanSummary, len(st.Todos), countCompleted(st.Todos), st.LastError)
		st.ContextSummary = summaryText
		st.HistorySummary = summaryText
	}
	st.Messages = []provider.Message{{Role: "system", Content: summaryText}}
	_ = memory.PersistHistorySummary(st.Runtime, summaryText)
	after := estimateTokens(st)
	st.CompressionEvents = append(st.CompressionEvents, state.CompressionEvent{
		BeforeTokens: before, AfterTokens: after, RemovedMessages: 1,
	})
	st.Metadata["compression_count"] = float64(compressions + 1)
	event.EmitCustom(w, map[string]any{"type": "context_compressed", "before_tokens": before, "after_tokens": after})
	event.EmitGraph(w, "context_compressor", map[string]any{"next": "verifier", "before_tokens": before, "after_tokens": after})
	st.ContextNextNode = "verifier"
	return "verifier"
}

func renderRecentMessages(st *state.GraphState) string {
	var b strings.Builder
	n := len(st.Messages)
	start := n - 12
	if start < 0 {
		start = 0
	}
	for _, m := range st.Messages[start:] {
		if m.Role == "tool" {
			b.WriteString(fmt.Sprintf("[tool] %s\n", truncateStr(m.Content, 500)))
			continue
		}
		if len(m.ToolCalls) > 0 {
			for _, tc := range m.ToolCalls {
				b.WriteString(fmt.Sprintf("[%s → %s] %s\n", m.Role, tc.Function.Name, truncateStr(tc.Function.Arguments, 200)))
			}
			continue
		}
		b.WriteString(fmt.Sprintf("[%s] %s\n", m.Role, truncateStr(m.Content, 500)))
	}
	return b.String()
}

func renderSummaryJSON(parsed map[string]any) string {
	keys := []string{"task_summary", "plan_summary", "todos", "acceptance_criteria", "verification_commands", "research_notes", "sources", "history_summary", "latest_events"}
	var b strings.Builder
	for _, k := range keys {
		if v, ok := parsed[k]; ok {
			b.WriteString(fmt.Sprintf("- %s: %v\n", k, v))
		}
	}
	return b.String()
}

func countCompleted(todos []state.TodoItem) int {
	n := 0
	for _, t := range todos {
		if t.Status == "completed" {
			n++
		}
	}
	return n
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// VerifierNode 验收节点：只读检查 + 严格 JSON 结论。
func VerifierNode(ctx context.Context, client *provider.Client, st *state.GraphState, w event.Writer) string {
	st.VerificationChecks = nil
	system := verifierSystemPrompt()
	user := fmt.Sprintf("Verify the completed work.\n\n%s", memory.Render(memory.Build(st)))
	msgs := []provider.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}
	toolList := tools.BuildReadOnlyTools(st.Runtime)
	updated, _, err := loop.ReActLoop(ctx, client, msgs, toolList, VerifierMaxLoops, st.Runtime, w, "verifier")
	st.Messages = append(st.Messages, updated[len(msgs):]...)
	st.Attempts++

	verdict := map[string]any{
		"passed": false, "reason": "verifier produced no verdict", "checks": []any{},
		"recommended_next_instruction": "",
	}
	switch {
	case err != nil:
		// 真正的 LLM 调用失败：把原始错误带出来，别和"循环耗尽"混为一谈。
		st.LastError = err.Error()
		verdict["reason"] = "verifier LLM call failed: " + err.Error()
	case lastAssistant(updated) == "":
		// 模型一直在调工具没给结论，通常是撞上了 VerifierMaxLoops。
		st.LastError = "verifier hit loop limit without a final answer"
		verdict["reason"] = "verifier hit loop limit without a verdict"
	default:
		last := lastAssistant(updated)
		if parsed, perr := extractJSON(last); perr == nil {
			verdict = parsed
		} else {
			st.LastError = "verifier returned non-JSON: " + truncateStr(last, 300)
			verdict["reason"] = "verifier returned non-JSON verdict"
		}
	}
	passed, _ := verdict["passed"].(bool)
	reason, _ := verdict["reason"].(string)
	nextInstr, _ := verdict["recommended_next_instruction"].(string)
	if checks, ok := verdict["checks"].([]any); ok {
		for _, c := range checks {
			if m, ok := c.(map[string]any); ok {
				name, _ := m["name"].(string)
				cp, _ := m["passed"].(bool)
				detail, _ := m["detail"].(string)
				st.VerificationChecks = append(st.VerificationChecks, state.VerificationCheck{Name: name, Passed: cp, Detail: detail})
			}
		}
	}
	st.Passed = passed
	st.VerifierSummary = reason
	event.EmitCustom(w, map[string]any{
		"type": "verifier_verdict", "passed": passed, "reason": reason,
		"checks": st.VerificationChecks, "attempts": st.Attempts,
	})

	if passed {
		for i := range st.Todos {
			if st.Todos[i].Status != "completed" {
				st.Todos[i].Status = "completed"
			}
		}
		_ = tools.PersistTodos(st.Runtime, st)
		st.ContextNextNode = "final"
		event.EmitCustom(w, map[string]any{"type": "todo_update", "todos": st.Todos})
		event.EmitGraph(w, "verifier", map[string]any{"next": "final", "passed": true})
		return "context_monitor"
	}
	// 失败：还有次数就回 planner，否则收尾
	if st.Attempts >= st.MaxAttempts {
		st.ContextNextNode = "final"
		event.EmitGraph(w, "verifier", map[string]any{"next": "final", "passed": false, "reason": "max attempts reached"})
		return "context_monitor"
	}
	st.LastError = reason
	if nextInstr != "" {
		st.LastError = st.LastError + " | next: " + nextInstr
	}
	st.ContextNextNode = "planner"
	event.EmitGraph(w, "verifier", map[string]any{"next": "planner", "passed": false, "reason": reason})
	return "context_monitor"
}

func lastAssistant(msgs []provider.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" && msgs[i].Content != "" {
			return msgs[i].Content
		}
	}
	return ""
}

// FinalNode 收尾节点：组装最终答案。
func FinalNode(st *state.GraphState, w event.Writer) string {
	var b strings.Builder
	b.WriteString("## " + st.Task + "\n\n")
	if st.Passed {
		b.WriteString("**Status: PASSED**\n\n")
	} else {
		b.WriteString("**Status: " + statusWord(st) + "**\n\n")
	}
	if st.PlanSummary != "" {
		b.WriteString("### Plan\n" + st.PlanSummary + "\n")
	}
	if len(st.Todos) > 0 {
		b.WriteString("\n### Todos\n")
		for _, t := range st.Todos {
			b.WriteString(fmt.Sprintf("- [%s] %s\n", t.Status, t.Content))
		}
	}
	if len(st.Sources) > 0 {
		b.WriteString("\n### Sources\n")
		for _, s := range st.Sources {
			b.WriteString(fmt.Sprintf("- %s <%s>\n", s.Title, s.URL))
		}
	}
	if st.VerifierSummary != "" {
		b.WriteString("\n### Verification\n" + st.VerifierSummary + "\n")
	}
	if st.FinalAnswer == "" {
		st.FinalAnswer = b.String()
	} else {
		st.FinalAnswer = st.FinalAnswer + "\n\n---\n" + b.String()
	}
	event.EmitGraph(w, "final", map[string]any{"final_answer": st.FinalAnswer, "passed": st.Passed})
	return "final"
}

func statusWord(st *state.GraphState) string {
	if st.Attempts >= st.MaxAttempts {
		return "FAILED after max attempts"
	}
	if st.LastError != "" {
		return "PARTIAL"
	}
	return "UNKNOWN"
}
