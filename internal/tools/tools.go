// Package tools 实现 Agent 可调用的全套工具（对应 Python 版 tools/ 目录）。
package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"zzhjarvis/internal/event"
	"zzhjarvis/internal/provider"
	"zzhjarvis/internal/state"
)

// Tool 是一个可执行工具。
type Tool struct {
	Name        string
	Description string
	Properties  map[string]any
	Required    []string
	Run         func(args map[string]any, rt *state.Runtime, w event.Writer) (map[string]any, error)
}

// Spec 生成给模型看的工具 schema。
func (t Tool) Spec() provider.ToolSpec {
	return provider.ToolSpec{
		Type: "function",
		Function: provider.ToolFunctionSpec{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  provider.ObjectParams(t.Properties, t.Required),
		},
	}
}

// ---- 参数读取助手 ----

func argString(args map[string]any, key string) string {
	if v, ok := args[key]; ok && v != nil {
		return fmt.Sprintf("%v", v)
	}
	return ""
}

func argInt(args map[string]any, key string, def int) int {
	if v, ok := args[key]; ok && v != nil {
		switch n := v.(type) {
		case float64:
			return int(n)
		case int:
			return n
		}
	}
	return def
}

// ---- 路径解析 ----

// resolveWorkspacePath 把模型传入的路径（可能带 workspace/ 前缀）解析为工作区内的绝对路径。
func resolveWorkspacePath(rt *state.Runtime, p string) (string, error) {
	if strings.TrimSpace(p) == "" {
		return "", errors.New("file_path is required")
	}
	normalized := strings.ReplaceAll(p, "\\", "/")
	normalized = strings.TrimPrefix(normalized, "workspace/")
	normalized = strings.TrimPrefix(normalized, "/workspace/")
	// 沙箱：拒绝 Windows 盘符（C:/...）、根绝对路径（/...）、家目录（~/...）
	if len(normalized) >= 2 && normalized[1] == ':' && normalized[0] >= 'A' && normalized[0] <= 'Z' {
		return "", errors.New("absolute drive paths are not allowed inside the workspace")
	}
	if len(normalized) >= 2 && normalized[1] == ':' && normalized[0] >= 'a' && normalized[0] <= 'z' {
		return "", errors.New("absolute drive paths are not allowed inside the workspace")
	}
	if strings.HasPrefix(normalized, "/") {
		return "", errors.New("absolute paths are not allowed inside the workspace")
	}
	if strings.HasPrefix(normalized, "~") {
		return "", errors.New("home-directory paths are not allowed inside the workspace")
	}
	abs := filepath.Join(rt.Workspace, normalized)
	return rt.AssertWorkspacePath(abs)
}

// strSlice 把 args 里可能是 []any 或 []string 的字段转成 []string。
func strSlice(args map[string]any, key string) []string {
	v, ok := args[key]
	if !ok || v == nil {
		return nil
	}
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			out = append(out, fmt.Sprintf("%v", item))
		}
		return out
	case string:
		if strings.TrimSpace(s) == "" {
			return nil
		}
		return []string{s}
	}
	return nil
}

// ---- 文件工具 ----

// readFile 对应 Python 的 _read_file_tool：记录快照，支持 offset/limit 分页。
func readFile(args map[string]any, rt *state.Runtime, _ event.Writer) (map[string]any, error) {
	path := argString(args, "file_path")
	offset := argInt(args, "offset", 0)
	limit := argInt(args, "limit", 0)
	abs, err := resolveWorkspacePath(rt, path)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	if limit < 0 {
		return map[string]any{"ok": false, "error": "limit must be >= 0"}, nil
	}
	if offset < 0 {
		return map[string]any{"ok": false, "error": "offset must be >= 0"}, nil
	}
	content, err := os.ReadFile(abs)
	if err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("cannot read %s: %v", path, err)}, nil
	}
	text := string(content)
	total := len(text)
	if offset > total {
		// 调用方给的 offset 超过文件长度时，text[offset:] 会直接 panic；这里降级为普通错误。
		return map[string]any{
			"ok":     false,
			"error":  fmt.Sprintf("offset %d is beyond end of %s (length %d)", offset, path, total),
			"length": total,
		}, nil
	}
	end := total
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	complete := end >= total
	rt.RecordRead(abs, complete)
	return map[string]any{
		"ok":       true,
		"content":  text[offset:end],
		"complete": complete,
	}, nil
}

// writeFile 对应 Python 的 _write_file_tool：已存在的文件必须先读过。
func writeFile(args map[string]any, rt *state.Runtime, _ event.Writer) (map[string]any, error) {
	path := argString(args, "file_path")
	content := argString(args, "content")
	abs, err := resolveWorkspacePath(rt, path)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	if _, err := os.Stat(abs); err == nil {
		if _, read := rt.SnapshotFor(abs); !read {
			return map[string]any{"ok": false, "error": fmt.Sprintf("File %s already exists and was not read first. Read it before writing.", path)}, nil
		}
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("cannot write %s: %v", path, err)}, nil
	}
	return map[string]any{"ok": true, "wrote": path}, nil
}

// editFile 对应 Python 的 _edit_file_tool：唯一匹配才允许修改。
func editFile(args map[string]any, rt *state.Runtime, _ event.Writer) (map[string]any, error) {
	path := argString(args, "file_path")
	oldText := argString(args, "old_text")
	newText := argString(args, "new_text")
	if oldText == "" {
		return map[string]any{"ok": false, "error": "old_text must not be empty"}, nil
	}
	abs, err := resolveWorkspacePath(rt, path)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("cannot read %s: %v", path, err)}, nil
	}
	content := string(raw)
	count := strings.Count(content, oldText)
	if count == 0 {
		return map[string]any{"ok": false, "error": fmt.Sprintf("old_text not found in %s", path)}, nil
	}
	if count > 1 {
		return map[string]any{"ok": false, "error": fmt.Sprintf("old_text found %d times in %s; use a longer unique snippet", count, path)}, nil
	}
	if _, read := rt.SnapshotFor(abs); !read {
		return map[string]any{"ok": false, "error": fmt.Sprintf("File %s was not read first. Read it before editing.", path)}, nil
	}
	updated := strings.Replace(content, oldText, newText, 1)
	if err := os.WriteFile(abs, []byte(updated), 0o644); err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("cannot write %s: %v", path, err)}, nil
	}
	return map[string]any{"ok": true, "modified": path}, nil
}

// grepFiles 对应 Python 的 grep_tool：在 workspace 内按正则搜索。
func grepFiles(args map[string]any, rt *state.Runtime, _ event.Writer) (map[string]any, error) {
	pattern := argString(args, "pattern")
	headLimit := argInt(args, "head_limit", 100)
	if pattern == "" {
		return map[string]any{"ok": false, "error": "pattern is required"}, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return map[string]any{"ok": false, "error": fmt.Sprintf("invalid regex: %v", err)}, nil
	}
	type match struct {
		Path       string `json:"path"`
		Line       int    `json:"line_number"`
		LineText   string `json:"line_text"`
	}
	var matches []match
	_ = filepath.Walk(rt.Workspace, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if shouldSkipDir(info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if len(matches) >= headLimit {
			return filepath.SkipDir
		}
		raw, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		rel, _ := filepath.Rel(rt.Workspace, p)
		for i, line := range strings.Split(string(raw), "\n") {
			if re.MatchString(line) {
				matches = append(matches, match{Path: rel, Line: i + 1, LineText: line})
				if len(matches) >= headLimit {
					break
				}
			}
		}
		return nil
	})
	if len(matches) == 0 {
		return map[string]any{"ok": true, "matches": []any{}, "note": "no matches found"}, nil
	}
	out := make([]any, 0, len(matches))
	for _, m := range matches {
		out = append(out, map[string]any{
			"path":        m.Path,
			"line_number": m.Line,
			"line_text":   m.LineText,
		})
	}
	return map[string]any{"ok": true, "matches": out}, nil
}

func shouldSkipDir(name string) bool {
	switch name {
	case ".zzhjarvis", ".git", "node_modules", "__pycache__", ".venv", "venv", ".idea":
		return true
	}
	return false
}

// ---- TODO 白板工具 ----

// TodoWriteToolArgs 规范化：接受字符串列表或带状态的对象。
func normalizeTodos(raw any) []state.TodoItem {
	switch v := raw.(type) {
	case []any:
		items := make([]state.TodoItem, 0, len(v))
		for i, item := range v {
			items = append(items, todoFromAny(item, i+1))
		}
		return items
	case []string:
		items := make([]state.TodoItem, 0, len(v))
		for i, s := range v {
			items = append(items, state.TodoItem{ID: fmt.Sprintf("todo-%d", i+1), Content: s, Status: "pending"})
		}
		return items
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return []state.TodoItem{{ID: "todo-1", Content: v, Status: "pending"}}
	}
	return nil
}

func todoFromAny(v any, idx int) state.TodoItem {
	switch item := v.(type) {
	case string:
		return state.TodoItem{ID: fmt.Sprintf("todo-%d", idx), Content: item, Status: "pending"}
	case map[string]any:
		content := fmt.Sprintf("%v", item["content"])
		status := "pending"
		if s, ok := item["status"].(string); ok && s != "" {
			status = s
		}
		note := ""
		if s, ok := item["note"].(string); ok {
			note = s
		}
		return state.TodoItem{ID: fmt.Sprintf("todo-%d", idx), Content: content, Status: status, Note: note}
	}
	return state.TodoItem{ID: fmt.Sprintf("todo-%d", idx), Content: fmt.Sprintf("%v", v), Status: "pending"}
}

// NormalizeTodosAny 是 normalizeTodos 的导出版本（供 nodes 等包使用）。
func NormalizeTodosAny(raw any) []state.TodoItem {
	return normalizeTodos(raw)
}

// todoWrite 对应 Python 的 _todo_write_tool：替换整个 TODO 白板并持久化。
func todoWrite(args map[string]any, rt *state.Runtime, st *state.GraphState, _ event.Writer) (map[string]any, error) {
	normalized := normalizeTodos(args["todos"])
	criteria := strSlice(args, "acceptance_criteria")
	commands := strSlice(args, "verification_commands")
	plan := argString(args, "plan_summary")

	st.Todos = normalized
	if len(criteria) > 0 {
		st.AcceptanceCriteria = criteria
	}
	if len(commands) > 0 {
		st.VerificationCommands = commands
	}
	if plan != "" {
		st.PlanSummary = plan
	}
	_ = PersistTodos(rt, st)
	return map[string]any{"ok": true, "todos": normalized, "updated": len(normalized)}, nil
}

// todoUpdate 对应 Python 的 update_todo_tool：更新单项状态。
func todoUpdate(args map[string]any, rt *state.Runtime, st *state.GraphState, _ event.Writer) (map[string]any, error) {
	id := argString(args, "todo_id")
	status := argString(args, "status")
	note := argString(args, "note")
	updated := false
	for i := range st.Todos {
		if st.Todos[i].ID == id {
			if status != "" {
				st.Todos[i].Status = status
			}
			if note != "" {
				st.Todos[i].Note = note
			}
			updated = true
			break
		}
	}
	if !updated {
		return map[string]any{"ok": false, "error": fmt.Sprintf("todo %s not found", id)}, nil
	}
	_ = PersistTodos(rt, st)
	return map[string]any{"ok": true, "todo": st.Todos}, nil
}

// PersistTodos 把 TODO 白板写入 workspace/TODO.md（模型可见的工作文件）。
func PersistTodos(rt *state.Runtime, st *state.GraphState) error {
	var b strings.Builder
	b.WriteString("# TODO.md\n\n")
	if st.PlanSummary != "" {
		b.WriteString("## Plan Summary\n\n" + st.PlanSummary + "\n\n")
	}
	if len(st.AcceptanceCriteria) > 0 {
		b.WriteString("## Acceptance Criteria\n\n")
		for _, c := range st.AcceptanceCriteria {
			b.WriteString("- " + c + "\n")
		}
		b.WriteString("\n")
	}
	if len(st.VerificationCommands) > 0 {
		b.WriteString("## Verification Commands\n\n```\n")
		for _, c := range st.VerificationCommands {
			b.WriteString(c + "\n")
		}
		b.WriteString("```\n\n")
	}
	b.WriteString("## Todos\n\n")
	for _, t := range st.Todos {
		b.WriteString(fmt.Sprintf("- [%s] %s (%s)\n", statusMark(t.Status), t.Content, t.ID))
		if t.Note != "" {
			b.WriteString("  - " + t.Note + "\n")
		}
	}
	return os.WriteFile(filepath.Join(rt.Workspace, "TODO.md"), []byte(b.String()), 0o644)
}

func statusMark(s string) string {
	switch s {
	case "completed":
		return "x"
	case "in_progress":
		return "~"
	case "blocked":
		return "!"
	default:
		return " "
	}
}

// ---- 笔记工具 ----

func notepadAppend(args map[string]any, rt *state.Runtime, _ event.Writer) (map[string]any, error) {
	title := argString(args, "title")
	content := argString(args, "content")
	if content == "" {
		return map[string]any{"ok": false, "error": "content is required"}, nil
	}
	path := filepath.Join(rt.Workspace, "NOTEPAD.md")
	var b strings.Builder
	if _, err := os.Stat(path); err == nil {
		raw, _ := os.ReadFile(path)
		b.Write(raw)
	}
	if title != "" {
		b.WriteString("\n## " + title + "\n\n")
	}
	b.WriteString(content + "\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	return map[string]any{"ok": true, "appended": title, "title": title}, nil
}

func notepadRead(args map[string]any, rt *state.Runtime, _ event.Writer) (map[string]any, error) {
	path := filepath.Join(rt.Workspace, "NOTEPAD.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{"ok": true, "content": "", "length": 0, "note": "notepad is empty"}, nil
	}
	return map[string]any{"ok": true, "content": string(raw), "length": len(raw)}, nil
}

// ---- 工具注册表 ----

// BuildTools 返回"写码专家"使用的全套工具。
func BuildTools(rt *state.Runtime, st *state.GraphState) []Tool {
	return []Tool{
		FileReadTool(),
		FileWriteTool(),
		FileEditTool(),
		GrepTool(),
		TodoWriteTool(st),
		TodoUpdateTool(st),
		NotepadAppendTool(),
		NotepadReadTool(),
		KBSearchTool(rt),
		WebSearchTool(rt),
		BashTool(rt),
	}
}

// BuildReadOnlyTools 返回 verifier 使用的只读工具集。
func BuildReadOnlyTools(rt *state.Runtime) []Tool {
	return []Tool{
		FileReadTool(),
		GrepTool(),
		NotepadReadTool(),
		WebSearchTool(rt),
		BashTool(rt),
	}
}

func FileReadTool() Tool {
	return Tool{
		Name:        "file_read",
		Description: "Read a file from the workspace. Files must be read before they can be modified. Use offset/limit for large files.",
		Properties: map[string]any{
			"file_path": map[string]any{"type": "string", "description": "Path to the file within the workspace, e.g. workspace/index.html"},
			"offset":    map[string]any{"type": "integer", "description": "Character offset to start reading from"},
			"limit":     map[string]any{"type": "integer", "description": "Maximum characters to read; 0 means read all"},
		},
		Required: []string{"file_path"},
		Run:      readFile,
	}
}

func FileWriteTool() Tool {
	return Tool{
		Name:        "file_write",
		Description: "Write content to a file in the workspace. Existing files must be read first.",
		Properties: map[string]any{
			"file_path": map[string]any{"type": "string", "description": "Path to the file, e.g. workspace/hello.py"},
			"content":   map[string]any{"type": "string", "description": "Full content to write"},
		},
		Required: []string{"file_path", "content"},
		Run:      writeFile,
	}
}

func FileEditTool() Tool {
	return Tool{
		Name:        "file_edit",
		Description: "Replace a unique snippet of text in an existing file. old_text must match exactly once.",
		Properties: map[string]any{
			"file_path": map[string]any{"type": "string", "description": "Path to the file"},
			"old_text":  map[string]any{"type": "string", "description": "Exact snippet to replace"},
			"new_text":  map[string]any{"type": "string", "description": "Replacement text"},
		},
		Required: []string{"file_path", "old_text", "new_text"},
		Run:      editFile,
	}
}

func GrepTool() Tool {
	return Tool{
		Name:        "grep",
		Description: "Search the workspace for a regex pattern. Returns file paths, line numbers and matching lines.",
		Properties: map[string]any{
			"pattern":    map[string]any{"type": "string", "description": "Regular expression to search for"},
			"head_limit": map[string]any{"type": "integer", "description": "Maximum number of matches to return"},
		},
		Required: []string{"pattern"},
		Run:      grepFiles,
	}
}

func TodoWriteTool(st *state.GraphState) Tool {
	return Tool{
		Name:        "todo_write",
		Description: "Replace the entire TODO board: plan summary, acceptance criteria, verification commands and a list of todos. Use this at the start of a task.",
		Properties: map[string]any{
			"todos":                 map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "List of todo items"},
			"acceptance_criteria":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "How success will be judged"},
			"verification_commands": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Shell commands to verify the result"},
			"plan_summary":          map[string]any{"type": "string", "description": "One-line summary of the plan"},
		},
		Required: []string{"todos"},
		Run: func(args map[string]any, rt *state.Runtime, w event.Writer) (map[string]any, error) {
			return todoWrite(args, rt, st, w)
		},
	}
}

func TodoUpdateTool(st *state.GraphState) Tool {
	return Tool{
		Name:        "todo_update",
		Description: "Update the status or note of a single todo item by id.",
		Properties: map[string]any{
			"todo_id": map[string]any{"type": "string", "description": "Todo id, e.g. todo-1"},
			"status":  map[string]any{"type": "string", "description": "pending | in_progress | completed | blocked"},
			"note":    map[string]any{"type": "string", "description": "Optional note"},
		},
		Required: []string{"todo_id", "status"},
		Run: func(args map[string]any, rt *state.Runtime, w event.Writer) (map[string]any, error) {
			return todoUpdate(args, rt, st, w)
		},
	}
}

func NotepadAppendTool() Tool {
	return Tool{
		Name:        "notepad_append",
		Description: "Append a section to the workspace notepad (NOTEPAD.md). Use it to store research notes that persist across attempts.",
		Properties: map[string]any{
			"title":   map[string]any{"type": "string", "description": "Section title"},
			"content": map[string]any{"type": "string", "description": "Content to append"},
		},
		Required: []string{"content"},
		Run:      notepadAppend,
	}
}

func NotepadReadTool() Tool {
	return Tool{
		Name:        "notepad_read",
		Description: "Read the workspace notepad (NOTEPAD.md).",
		Properties:  map[string]any{},
		Required:    nil,
		Run:         notepadRead,
	}
}

// sortStrings 供输出稳定排序使用。
func sortStrings(s []string) []string {
	out := append([]string{}, s...)
	sort.Strings(out)
	return out
}