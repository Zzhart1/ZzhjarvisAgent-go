// Package cli 负责把事件流渲染成终端可读的输出。
package cli

import (
	"fmt"
	"strings"

	"zzhjarvis/internal/event"
	"zzhjarvis/internal/state"
)

const (
	cReset  = "\x1b[0m"  //回复默认颜色
	cBold   = "\x1b[1m"  //加粗
	cCyan   = "\x1b[36m" //青色
	cGreen  = "\x1b[32m"
	cRed    = "\x1b[31m"
	cYellow = "\x1b[33m"
	cDim    = "\x1b[2m" //暗淡灰色
)

// Render 把一个事件渲染为一行（或多行）文本。返回空字符串表示无需展示。
func Render(ev event.Event) string {
	if ev.Type == "workspace" {
		if p, ok := ev.Payload.(map[string]any); ok {
			if path, ok := p["path"].(string); ok {
				return cCyan + "Workspace: " + path + cReset
			}
		}
	}
	//图节点流转事件，打印节点切换
	if ev.Type == "graph_event" {
		if p, ok := ev.Payload.(map[string]any); ok {
			/*因为节点名字（map 的 key）是动态不固定的，没法直接下标取值，所以用 for range 遍历，取出 map 里那唯一的一条节点数据。
			它不是用来批量处理多条的，只是借遍历的方式，取出这个唯一的键值对。*/
			for node, v := range p { //每一个graph_event只携带一个节点的状态，map里只有一条数据，循环只跑一次
				fields, _ := v.(map[string]any)
				if next, ok := fields["next"].(string); ok && next != "" {
					return fmt.Sprintf("%s[NODE] %s done%s → next: %s", cBold+cCyan, node, cReset, next)
				}
				if passed, ok := fields["passed"].(bool); ok {
					return fmt.Sprintf("%s[NODE] %s done%s → %v", cBold+cCyan, node, cReset, passed)
				}
				return fmt.Sprintf("%s[NODE] %s done%s", cBold+cCyan, node, cReset)
			}
		}
	}
	if ev.Type != "custom_event" {
		return ""
	}
	payload, ok := ev.Payload.(map[string]any)
	if !ok {
		return ""
	}
	typ, _ := payload["type"].(string)
	switch typ {
	case "text_delta":
		return "" //终端靠第五步单独流式打印，治理不回显
	case "session_started":
		return cDim + "session started" + cReset
	case "intent_decision": //意图判断，附带置信度
		route, _ := payload["route"].(string)
		reason, _ := payload["reason"].(string)
		conf := asFloat(payload, "confidence")
		if route == "chat" {
			return fmt.Sprintf("%s[INTENT]%s chat (%.0f%%) — %s", cYellow, cReset, conf*100, reason)
		}
		return fmt.Sprintf("%s[INTENT]%s workflow (%.0f%%) — %s", cCyan, cReset, conf*100, reason)
	case "plan_snapshot": //规划快照
		plan, _ := payload["plan_summary"].(string)
		todos := todoItems(payload, "todos")
		return fmt.Sprintf("%s[PLAN]%s %s (%d todos)", cBold, cReset, plan, len(todos))
	case "todo_update":
		if todos := todoItems(payload, "todos"); len(todos) > 0 {
			var b strings.Builder
			b.WriteString(cDim + "[TODO] board:" + cReset + "\n")
			for _, t := range todos {
				b.WriteString(fmt.Sprintf("  - [%s] %s\n", t.Status, t.Content))
			}
			return strings.TrimRight(b.String(), "\n")
		}
		return cDim + "[TODO] board updated" + cReset
	case "handoff": //角色转交
		from, _ := payload["from"].(string)
		to, _ := payload["to"].(string)
		instr, _ := payload["instruction"].(string)
		return fmt.Sprintf("%s[HANDOFF]%s %s → %s: %s", cYellow, cReset, from, to, truncate(instr, 120))
	case "tool_call":
		tool, _ := payload["tool"].(string)
		args, _ := payload["args"].(string)
		node, _ := payload["node"].(string)
		return fmt.Sprintf("  %s[TOOL]%s %s.%s(%s)", cCyan, cReset, node, tool, truncate(args, 80))
	case "tool_result":
		tool, _ := payload["tool"].(string)
		ok, _ := payload["ok"].(bool)
		mark := cGreen + "OK" + cReset
		if !ok {
			mark = cRed + "FAILED" + cReset
		}
		return fmt.Sprintf("  %s[RESULT]%s %s → %s", cDim, cReset, tool, mark)
	case "approval_requested":
		id, _ := payload["id"].(string)
		cmd, _ := payload["command"].(string)
		reason, _ := payload["risk_reason"].(string)
		return fmt.Sprintf("%s[APPROVAL]%s #%s 需要审批：%s（%s）", cYellow, cReset, id, cmd, reason)
	case "approval_granted":
		return cGreen + "[APPROVAL] 已批准" + cReset
	case "approval_denied":
		return cRed + "[APPROVAL] 已拒绝" + cReset
	case "bash_blocked": //危险命令拦截
		cmd, _ := payload["command"].(string)
		return cRed + "[BLOCKED] 危险命令已拦截：" + cmd + cReset
	case "memory_snapshot":
		return cDim + "[MEMORY] layered snapshot taken" + cReset
	case "context_summary":
		tokens := asInt(payload, "tokens")
		limit := asInt(payload, "limit")
		compress, _ := payload["should_compress"].(bool)
		extra := ""
		if compress {
			extra = cYellow + " → compressing" + cReset
		}
		return fmt.Sprintf("%s[CONTEXT]%s ~%d tokens / %d limit%s", cDim, cReset, tokens, limit, extra)
	case "context_compressed":
		before := asInt(payload, "before_tokens")
		after := asInt(payload, "after_tokens")
		return fmt.Sprintf("%s[COMPRESS]%s %d → %d tokens", cYellow, cReset, before, after)
	case "verifier_verdict": //验收结果
		passed, _ := payload["passed"].(bool)
		reason, _ := payload["reason"].(string)
		attempts := asInt(payload, "attempts")
		if passed {
			return fmt.Sprintf("%s[VERIFY]%s PASSED (attempt %d): %s", cBold+cGreen, cReset, attempts, reason)
		}
		return fmt.Sprintf("%s[VERIFY]%s FAILED (attempt %d): %s", cBold+cRed, cReset, attempts, reason)
	case "checkpoint_saved":
		mode, _ := payload["mode"].(string)
		status, _ := payload["status"].(string)
		node, _ := payload["latest_node"].(string)
		return cDim + fmt.Sprintf("[CHECKPOINT] %s/%s @%s saved", mode, status, node) + cReset
	case "trace_summary": //taace追踪日志保存
		id, _ := payload["trace_id"].(string)
		dir, _ := payload["trace_dir"].(string)
		return fmt.Sprintf("%s[TRACE]%s %s → %s", cCyan, cReset, id, dir)
	case "chat_response":
		content, _ := payload["content"].(string)
		return cBold + "Chat: " + cReset + content
	case "resumed":
		task, _ := payload["task"].(string)
		attempts := asInt(payload, "attempts")
		return fmt.Sprintf("%s[RESUME]%s continuing from checkpoint (attempt %d): %s", cYellow, cReset, attempts, truncate(task, 80))
	}
	return ""
}

// ---- 类型安全的载荷读取（事件载荷里是 Go 原生类型，不是 JSON）----

func asFloat(p map[string]any, key string) float64 {
	switch v := p[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	}
	return 0
}

func asInt(p map[string]any, key string) int {
	switch v := p[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	}
	return 0
}

func todoItems(p map[string]any, key string) []state.TodoItem {
	if v, ok := p[key].([]state.TodoItem); ok {
		return v
	}
	return nil
}

// RenderFinal 任务跑完结束时，渲染最终汇总摘要
func RenderFinal(st *state.GraphState) string {
	var b strings.Builder
	// 上游若因 panic 等原因没拿到状态，这里不能直接解引用，否则报错信息会被二次崩溃盖掉。
	if st == nil {
		b.WriteString("\n" + cRed + "状态：内部错误（最终状态为空，请查看 trace）" + cReset + "\n")
		return b.String()
	}
	b.WriteString("\n" + cBold + "===== 完成 =====" + cReset + "\n")
	if st.Passed {
		b.WriteString(cGreen + "状态：PASSED" + cReset + "\n")
	} else if st.Attempts >= st.MaxAttempts {
		b.WriteString(cRed + "状态：FAILED (达到最大尝试次数)" + cReset + "\n")
	} else {
		b.WriteString(cYellow + "状态：PARTIAL / 其他" + cReset + "\n")
	}
	b.WriteString("任务：" + st.Task + "\n")
	b.WriteString("尝试次数：" + fmt.Sprintf("%d/%d\n", st.Attempts, st.MaxAttempts))
	if st.VerifierSummary != "" {
		b.WriteString("验收结论：" + st.VerifierSummary + "\n")
	}
	if len(st.Sources) > 0 {
		b.WriteString("来源：" + fmt.Sprintf("%d 条\n", len(st.Sources)))
	}
	if st.FinalAnswer != "" {
		b.WriteString("\n" + cBold + "----- 最终答案 -----" + cReset + "\n")
		b.WriteString(st.FinalAnswer + "\n")
	}
	return b.String()
}

// 截断字符串：太长的命令、文本只保留前面 max 个字符，末尾加 `…`，防止终端一行炸掉。
func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}