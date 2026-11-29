// Package provider 实现 LLM 客户端。
// 不依赖第三方 SDK：直接手写 HTTP 调用 OpenAI 兼容接口（/chat/completions）。
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---- 消息与工具调用模型（对应 langchain 的 Message / ToolMessage）----

// Message 是一条消息。Role 取值：system / user / assistant / tool。
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}

// ToolCall 是模型发出的"我要调用工具"请求（assistant 消息里携带）。
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

// ToolFunction 是工具调用的名字与 JSON 参数。
type ToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolFunctionSpec 是工具 schema（给模型看的说明书）。
type ToolFunctionSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// ToolSpec 是 OpenAI tools 数组里的一个元素。
type ToolSpec struct {
	Type     string           `json:"type"`
	Function ToolFunctionSpec `json:"function"`
}

// ObjectParams 构造一个 JSON-Schema 的 object 类型参数描述。
func ObjectParams(props map[string]any, required []string) map[string]any {
	// nil 会被序列化成 JSON null，而 OpenAI 兼容接口要求 properties 是 object、
	// required 是 array；传 null 会被直接判 400（例如 notepad_read 这类无参工具）。
	if props == nil {
		props = map[string]any{}
	}
	if required == nil {
		required = []string{}
	}
	return map[string]any{
		"type":       "object",
		"properties": props,
		"required":   required,
	}
}

// ---- 客户端 ----

// Client 封装一个 OpenAI 兼容接口。
type Client struct {
	APIKey  string
	Model   string
	BaseURL string
	HTTP    *http.Client
}

// chatRequest 是 /chat/completions 的请求体。
type chatRequest struct {
	Model       string     `json:"model"`
	Messages    []Message  `json:"messages"`
	Tools       []ToolSpec `json:"tools,omitempty"`
	Temperature float64    `json:"temperature"`
	Stream      bool       `json:"stream,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
}

type apiErrorBody struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

// NewClient 从环境变量构建客户端（对应 Python 的 create_model()）。
func NewClient() (*Client, error) {
	LoadEnv()
	apiKey := os.Getenv("API_KEY")
	model := os.Getenv("MODEL")
	baseURL := os.Getenv("BASE_URL")
	var missing []string
	//`[][2]string`：是一个**二维数组**，每一项是一个长度为 2 的字符串数组 `[名字, 值]`
	for _, kv := range [][2]string{{"API_KEY", apiKey}, {"MODEL", model}, {"BASE_URL", baseURL}} {
		if strings.TrimSpace(kv[1]) == "" {
			missing = append(missing, kv[0])
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required .env setting(s): %s", strings.Join(missing, ", "))
	}
	baseURL = strings.TrimRight(baseURL, "/")
	if !hasVersionPath(baseURL) {
		// 兼容 platform.deepseek.com/v1 之外只填域名的情况；
		// 已经带版本段的不再补（方舟是 /api/v3，补成 /v3/v1 会 404）
		baseURL = baseURL + "/v1"
	}
	return &Client{
		APIKey:  apiKey,
		Model:   model,
		BaseURL: baseURL,
		HTTP:    &http.Client{Timeout: 180 * time.Second},
	}, nil
}

// hasVersionPath 判断 base URL 的最后一段是否已经是版本段（/v1、/v3、/v4…）。
// DeepSeek 用 /v1，火山方舟用 /api/v3，所以不能无脑再补一层 /v1。
func hasVersionPath(u string) bool {
	seg := u
	if i := strings.LastIndex(seg, "/"); i >= 0 {
		seg = seg[i+1:]
	}
	if len(seg) < 2 || seg[0] != 'v' {
		return false
	}
	for _, c := range seg[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Chat 发起一次对话。tools 为空时表示不提供工具（普通补全）。
func (c *Client) Chat(ctx context.Context, messages []Message, tools []ToolSpec) (Message, error) {
	payload := chatRequest{
		Model:       c.Model,
		Messages:    messages,
		Temperature: 0,
	}
	if len(tools) > 0 {
		payload.Tools = tools
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Message{}, fmt.Errorf("marshal request: %w", err)
	}
	url := c.BaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return Message{}, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Message{}, fmt.Errorf("call LLM: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Message{}, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var e apiErrorBody
		_ = json.Unmarshal(raw, &e)
		msg := e.Error.Message
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return Message{}, fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, msg)
	}
	var parsed chatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Message{}, fmt.Errorf("parse response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return Message{}, fmt.Errorf("empty choices in LLM response")
	}
	return parsed.Choices[0].Message, nil
}

// ---- 极简 .env 加载（对应 python-dotenv 的核心行为）----

// LoadEnv 从当前目录向上查找 .env 并加载（不覆盖已存在的环境变量）。
func LoadEnv() {
	if path := findEnvFile(); path != "" {
		_ = loadEnvFile(path)
	}
}

func findEnvFile() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		candidate := filepath.Join(dir, ".env")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func loadEnvFile(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eq := strings.Index(line, "=")
		if eq < 1 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		value := strings.TrimSpace(line[eq+1:])
		// 去掉行内注释（# 前的空格），保留 # 之后无空格的值
		if idx := strings.Index(value, " #"); idx >= 0 {
			value = strings.TrimSpace(value[:idx])
		}
		if os.Getenv(key) == "" {
			_ = os.Setenv(key, value)
		}
	}
	return nil
}
