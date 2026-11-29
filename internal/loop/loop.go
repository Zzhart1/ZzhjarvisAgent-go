// Package loop 提供通用 ReAct 循环（对应 LangGraph 里每个 Agent 节点内部的 ReAct 行为）。
package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"zzhjarvis/internal/event"
	"zzhjarvis/internal/provider"
	"zzhjarvis/internal/state"
	"zzhjarvis/internal/tools"
)

// ReActLoop 反复调用模型：有 tool_calls 就执行并回填结果，直到模型给出最终文本。
// 返回完整消息列表（含新增的 assistant/tool 消息）与工具调用次数。
func ReActLoop(
	ctx context.Context,
	client *provider.Client,
	msgs []provider.Message,
	toolList []tools.Tool,
	maxLoops int,
	rt *state.Runtime,
	w event.Writer,
	node string,
) ([]provider.Message, int, error) {
	if len(msgs) == 0 || client == nil {
		return msgs, 0, nil
	}
	all := append([]provider.Message{}, msgs...)
	toolCalls := 0
	byName := make(map[string]tools.Tool, len(toolList))
	specs := make([]provider.ToolSpec, 0, len(toolList))
	for _, t := range toolList {
		byName[t.Name] = t
		specs = append(specs, t.Spec())
	}

	for i := 0; i < maxLoops; i++ {
		// 流式回调：只负责把增量转成事件，不做任何聚合（聚合在 ChatStream 里完成）
		emit := func(d provider.StreamDelta) error {
			if d.Text != "" {
				event.EmitCustom(w, map[string]any{"type": "text_delta", "text": d.Text, "node": node})
			}
			for _, tc := range d.ToolCalls {
				if tc.Name != "" { // 只在名字首帧通知一次，避免参数分片刷屏
					event.EmitCustom(w, map[string]any{"type": "tool_call_streaming", "tool": tc.Name, "node": node})
				}
			}
			return nil
		}

		promptChars := 0
		for _, m := range all {
			promptChars += len(m.Content)
			for _, tc := range m.ToolCalls {
				promptChars += len(tc.Function.Name) + len(tc.Function.Arguments)
			}
		}

		t0 := time.Now()
		resp, err := client.ChatStream(ctx, all, specs, emit)
		completionChars := len(resp.Content)
		for _, tc := range resp.ToolCalls {
			completionChars += len(tc.Function.Arguments)
		}
		// 失败也要发，否则超时那次在报告里凭空消失
		event.EmitCustom(w, map[string]any{
			"type":             "llm_usage",
			"node":             node,
			"ms":               time.Since(t0).Milliseconds(),
			"prompt_chars":     promptChars,
			"completion_chars": completionChars,
			"failed":           err != nil,
		})
		if err != nil {
			return all, toolCalls, fmt.Errorf("node %s LLM call failed: %w", node, err)
		}

		all = append(all, resp)
		if len(resp.ToolCalls) == 0 {
			break // 模型给出了最终文本
		}
		for _, tc := range resp.ToolCalls {
			toolCalls++
			event.EmitCustom(w, map[string]any{
				"type": "tool_call",
				"tool": tc.Function.Name,
				"args": tc.Function.Arguments,
				"node": node,
			})
			var args map[string]any
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
				args = map[string]any{}
			}
			result, runErr := executeTool(byName, tc, args, rt, w, node)
			payload, _ := json.Marshal(result)
			all = append(all, provider.Message{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    string(payload),
			})
			ok := false
			if v, exists := result["ok"]; exists {
				ok, _ = v.(bool)
			}
			if runErr != nil {
				ok = false
			}
			event.EmitCustom(w, map[string]any{
				"type": "tool_result",
				"tool": tc.Function.Name,
				"ok":   ok,
				"node": node,
			})
		}
	}
	return all, toolCalls, nil
}

func executeTool(
	byName map[string]tools.Tool,
	tc provider.ToolCall,
	args map[string]any,
	rt *state.Runtime,
	w event.Writer,
	node string,
) (map[string]any, error) {
	t, ok := byName[tc.Function.Name]
	if !ok {
		return map[string]any{"ok": false, "error": fmt.Sprintf("unknown tool: %s", tc.Function.Name)}, fmt.Errorf("unknown tool %s", tc.Function.Name)
	}
	result, err := t.Run(args, rt, w)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, err
	}
	return result, nil
}
