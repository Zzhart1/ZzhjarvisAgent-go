// Package agents 实现两个专家子 Agent（对应 Python 版 agents/ 目录）。
// 两者都跑 ReAct 循环，区别只在：绑定什么工具 + 用什么系统提示词。
package agents

import (
	"context"
	"fmt"

	"zzhjarvis/internal/event"
	"zzhjarvis/internal/loop"
	"zzhjarvis/internal/provider"
	"zzhjarvis/internal/state"
	"zzhjarvis/internal/tools"
)

// RunSearchAgent 搜索专家：只允许 web_search + 笔记工具，纯研究、不改文件。
func RunSearchAgent(
	ctx context.Context,
	client *provider.Client,
	st *state.GraphState,
	instruction string,
	w event.Writer,
	maxLoops int,
) (string, error) {
	toolList := []tools.Tool{
		tools.WebSearchTool(st.Runtime),
		tools.NotepadAppendTool(),
		tools.NotepadReadTool(),
	}
	system := "You are the SEARCH specialist in a multi-agent coding system.\n" +
		"Your ONLY job is research: gather accurate, current information.\n" +
		"Rules:\n" +
		"- Use web_search to look up facts. Never invent URLs, numbers or quotes.\n" +
		"- Save useful findings to the notepad with notepad_append.\n" +
		"- Do NOT write files, do NOT run commands, do NOT modify the workspace.\n" +
		"- Keep working until you have enough information, then answer with a concise research summary (bullet points with sources)."
	msgs := []provider.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: instruction},
	}
	final, _, err := loop.ReActLoop(ctx, client, msgs, toolList, maxLoops, st.Runtime, w, "search_agent")
	if err != nil {
		return "", err
	}
	return lastAssistantText(final), nil
}

// RunCodeAgent 写码专家：全套工具 + TODO 更新权限。
func RunCodeAgent(
	ctx context.Context,
	client *provider.Client,
	st *state.GraphState,
	instruction string,
	w event.Writer,
	maxLoops int,
) (string, error) {
	toolList := tools.BuildTools(st.Runtime, st)
	system := "You are the CODE specialist in a multi-agent coding system.\n" +
		"Your job is to implement the task inside the workspace.\n" +
		"Rules:\n" +
		"- Read files before modifying them. Use file_edit for targeted changes.\n" +
		"- Keep TODO.md current with todo_update as you work.\n" +
		"- Use run_bash to test / verify what you build.\n" +
		"- Use web_search if you need facts; store notes in the notepad.\n" +
		"- Put temporary scripts, logs and intermediate output under .zzhjarvis/scratch/ — never in the workspace root.\n" +
		"- Before you finish, delete your own temporary files (e.g. rm -f check_*.py, rm -rf .zzhjarvis/scratch). " +
		"The workspace root must end up containing only the deliverable plus TODO.md and NOTEPAD.md.\n" +
		"- Finish with a concise summary: what you built, where, and how to run it."
	msgs := []provider.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: instruction},
	}
	final, _, err := loop.ReActLoop(ctx, client, msgs, toolList, maxLoops, st.Runtime, w, "code_agent")
	if err != nil {
		return "", fmt.Errorf("code agent failed: %w", err)
	}
	return lastAssistantText(final), nil
}

func lastAssistantText(msgs []provider.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" && msgs[i].Content != "" {
			return msgs[i].Content
		}
	}
	return ""
}
