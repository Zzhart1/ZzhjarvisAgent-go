// 一边接收大模型流式返回（SSE stream），一边通过 emit 回调向外吐出增量内容（文本片段 / 工具调用分片）；流结束后，组装成完整的 assistant Message 返回，和非流式 Chat 接口返回结构对齐，上层可以无缝切换流式 / 非流式**。
package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

// ToolCallDelta 是一帧里的工具调用增量。arguments 是分片来的，不能单独解析。
type ToolCallDelta struct {
	Index    int
	ID       string
	Name     string
	ArgsFrag string
}

// StreamDelta 是一次回调拿到的增量：要么是文本，要么是工具调用碎片。
type StreamDelta struct {
	Text      string
	ToolCalls []ToolCallDelta
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
	} `json:"choices"`
}

// ChatStream 流式对话：边读边回调，返回值与 Chat 完全一致，方便上层替换。
func (c *Client) ChatStream(
	ctx context.Context,
	messages []Message,
	tools []ToolSpec,
	emit func(StreamDelta) error,
) (Message, error) {
	payload := chatRequest{Model: c.Model, Messages: messages, Temperature: 0, Stream: true}
	if len(tools) > 0 {
		payload.Tools = tools
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Message{}, fmt.Errorf("marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Message{}, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Message{}, fmt.Errorf("call LLM: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		var e apiErrorBody
		_ = json.Unmarshal(raw, &e)
		msg := e.Error.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return Message{}, fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, msg)
	}

	var sb strings.Builder
	calls := map[int]*ToolCall{}
	var order []int

	//bufio.Scanner 逐行读取 SSE 流（重点循环）
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue // 空行分隔符 / 心跳注释
		}
		if !strings.HasPrefix(line, "data:") {
			continue // event: xxx 之类的行一律忽略
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var ch streamChunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			continue // 单帧坏掉不该让整轮失败
		}
		if len(ch.Choices) == 0 {
			continue
		}
		//ch.Choices[0]`：硬编码取第 0 个 choice，只支持 n=1 的场景（绝大多数场景够用，但不通用）；
		d := ch.Choices[0].Delta
		var td StreamDelta
		if d.Content != "" {
			sb.WriteString(d.Content)
			td.Text = d.Content
		}
		for _, tc := range d.ToolCalls {
			cur, ok := calls[tc.Index]
			if !ok {
				cur = &ToolCall{Type: "function"}
				calls[tc.Index] = cur
				order = append(order, tc.Index)
			}
			if tc.ID != "" {
				cur.ID = tc.ID
			}
			if tc.Function.Name != "" {
				cur.Function.Name = tc.Function.Name
			}
			cur.Function.Arguments += tc.Function.Arguments // 关键：拼，不是覆盖
			td.ToolCalls = append(td.ToolCalls, ToolCallDelta{
				Index: tc.Index, ID: tc.ID, Name: tc.Function.Name, ArgsFrag: tc.Function.Arguments,
			})
		}
		if (td.Text != "" || len(td.ToolCalls) > 0) && emit != nil {
			if err := emit(td); err != nil {
				return Message{}, err
			}
		}
	}
	if ctx.Err() != nil {
		// 用户 Ctrl+C：把已收到的半截当结果返回，别当错误往上抛
		return Message{Role: "assistant", Content: sb.String()}, ctx.Err()
	}
	if err := sc.Err(); err != nil {
		return Message{}, fmt.Errorf("read stream: %w", err)
	}

	sort.Ints(order)
	msg := Message{Role: "assistant", Content: sb.String()}
	for _, i := range order {
		cur := calls[i]
		if cur.ID == "" {
			cur.ID = fmt.Sprintf("call_%d", i)
		}
		msg.ToolCalls = append(msg.ToolCalls, *cur)
	}
	return msg, nil
}
