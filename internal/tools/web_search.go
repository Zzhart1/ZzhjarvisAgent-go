// 专门给agent用：当LLM不知道实时信息或者需要查资料时，就调用这个工具
package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"zzhjarvis/internal/event"
	"zzhjarvis/internal/state"
)

// tavilyResponse 是 Tavily /search 返回结构的子集。
type tavilyResponse struct {
	Results []struct {
		Title   string `json:"title"`
		URL     string `json:"url"`
		Content string `json:"content"`
	} `json:"results"`
}

// webSearch 对应 Python 的 web_search_tool（Tavily）。
func webSearch(args map[string]any, rt *state.Runtime, _ event.Writer) (map[string]any, error) {
	query := argString(args, "query")
	maxResults := argInt(args, "max_results", 5)
	if query == "" {
		return map[string]any{"ok": false, "error": "query is required"}, nil
	}
	apiKey := os.Getenv("TAVILY_API_KEY")
	if apiKey == "" {
		return map[string]any{"ok": false, "error": "TAVILY_API_KEY is not set. Add it to .env to enable web search."}, nil
	}
	body, err := json.Marshal(map[string]any{
		"api_key":     apiKey,
		"query":       query,
		"max_results": maxResults,
	})
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Post("https://api.tavily.com/search", "application/json", bytes.NewReader(body))
	if err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("tavily request failed: %v", err)}, nil
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return map[string]any{"ok": false, "error": fmt.Sprintf("tavily HTTP %d: %s", resp.StatusCode, string(raw))}, nil
	}
	var parsed tavilyResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("parse tavily response: %v", err)}, nil
	}
	out := make([]any, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		out = append(out, map[string]any{
			"title":   r.Title,
			"url":     r.URL,
			"content": r.Content,
		})
	}
	return map[string]any{"ok": true, "results": out, "query": query}, nil
}

// WebSearchTool 返回联网搜索工具。
func WebSearchTool(_ *state.Runtime) Tool {
	return Tool{
		Name:        "web_search",
		Description: "Search the web for current information. Use it when the task needs facts, news or anything you do not know for sure.",
		Properties: map[string]any{
			"query":       map[string]any{"type": "string", "description": "Search query"},
			"max_results": map[string]any{"type": "integer", "description": "Maximum results to return"},
		},
		Required: []string{"query"},
		Run:      webSearch,
	}
}

//Tavily 是面向 AI Agent 的搜索 API。区别于给人使用的搜索引擎，
// 它会自动抓取网页、过滤广告和 HTML 噪音，提取正文摘要，以结构
// 化 JSON 返回标题、链接、内容。它减少了爬虫、页面解析的开发成
// 本，输出干净的事实材料，专门用来补齐 LLM 缺少的实时互联网信息
// ，是 ReAct 类 Agent 非常常用的联网工具。
