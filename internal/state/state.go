// Package state 定义运行时状态与图状态（对应 Python 版 core/state.py 与 graph/state.py）。
package state

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"zzhjarvis/internal/approval"
	"zzhjarvis/internal/provider"
	"zzhjarvis/internal/rag"
)

// FileSnapshot 记录"读过哪些文件 + 读时的修改时间"，是"先读后改"机制的基础。
type FileSnapshot struct {
	MTime    int64 `json:"mtime_ns"`
	Complete bool  `json:"complete"`
}

// Runtime 是一次运行的执行环境配置，随工作流流转。
// 所有字段都是 json:"-"，所以它不会进 checkpoint。恢复时是新建一个 Runtime（workflow.go L106），审批模式和超时按本次命令行重来，不复用上次。
type Runtime struct {
	Workspace          string                                   `json:"-"`
	ReadFiles          map[string]FileSnapshot                  `json:"-"`
	ApprovalMode       string                                   `json:"-"`
	ApprovalHandler    func(approval.Request) approval.Decision `json:"-"`
	BashDefaultTimeout int                                      `json:"-"`
	BashMaxTimeout     int                                      `json:"-"`
	BashMaxOutputChars int                                      `json:"-"`
	CheckpointMode     string                                   `json:"-"`
	TraceMode          string                                   `json:"-"`
	ResumeFrom         string                                   `json:"-"`
	KB                 *rag.Index                               `json:"-"`
}

// RecordRead 记录一次文件读取快照。
func (r *Runtime) RecordRead(path string, complete bool) {
	if r.ReadFiles == nil {
		r.ReadFiles = map[string]FileSnapshot{}
	}
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	r.ReadFiles[path] = FileSnapshot{MTime: info.ModTime().UnixNano(), Complete: complete}
}

// SnapshotFor 查询某文件是否读过。
func (r *Runtime) SnapshotFor(path string) (FileSnapshot, bool) {
	s, ok := r.ReadFiles[path]
	return s, ok
}

// AssertWorkspacePath 强制路径必须位于 workspace 内（沙箱核心）。
func (r *Runtime) AssertWorkspacePath(path string) (string, error) {
	ws, err := filepath.Abs(r.Workspace)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if abs != ws && !strings.HasPrefix(abs, ws+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q is outside workspace %q", path, ws)
	}
	return abs, nil
}

// ---- 数据结构（对应 graph/state.py 的 TypedDict 字段）----

// TodoItem 是 TODO 白板上的一项。
type TodoItem struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	Status  string `json:"status"` // pending / in_progress / completed / blocked
	Note    string `json:"note"`   //备注，比如卡住原因，中间思路
}

// SourceItem 是搜索来源。
type SourceItem struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// AgentHandoff 是主管与专家之间的交接记录。
type AgentHandoff struct {
	FromAgent   string `json:"from_agent"`
	ToAgent     string `json:"to_agent"`
	Instruction string `json:"instruction"`
	Result      string `json:"result"`
}

// 校验器单条检查项，virifier（校验器）跑出来的一条检查结果
type VerificationCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// CompressionEvent 记录一次上下文压缩。
type CompressionEvent struct {
	BeforeTokens    int `json:"before_tokens"`
	AfterTokens     int `json:"after_tokens"`
	RemovedMessages int `json:"removed_messages"`
}

// RecallItem 是注入 planner 的一条检索结果。
type RecallItem struct {
	ID      string  `json:"id"`
	Problem string  `json:"problem"`
	Title   string  `json:"title"`
	Text    string  `json:"text"`
	Score   float64 `json:"score"`
	Source  string  `json:"source"`
}

// GraphState 是整个工作流共享的状态。
// Go 版本用可变结构体 + 指针传递，节点直接修改字段，不再需要 reducer。
type GraphState struct {
	Task    string   `json:"task"`
	Runtime *Runtime `json:"-"`

	Messages []provider.Message `json:"messages"`

	PlanSummary          string     `json:"plan_summary"`
	Todos                []TodoItem `json:"todos"`
	AcceptanceCriteria   []string   `json:"acceptance_criteria"`
	VerificationCommands []string   `json:"verification_commands"`
	Passed               bool       `json:"passed"`
	Attempts             int        `json:"attempts"`
	MaxAttempts          int        `json:"max_attempts"`
	FinalAnswer          string     `json:"final_answer"`

	IntentRoute      string  `json:"intent_route"`
	IntentReason     string  `json:"intent_reason"`
	IntentConfidence float64 `json:"intent_confidence"`
	ChatResponse     string  `json:"chat_response"`

	ResearchNotes      string              `json:"research_notes"`
	Sources            []SourceItem        `json:"sources"`
	Handoffs           []AgentHandoff      `json:"agent_handoffs"`
	CodeAgentSummary   string              `json:"code_agent_summary"`
	VerifierSummary    string              `json:"verifier_summary"`
	VerificationChecks []VerificationCheck `json:"verification_checks"`
	LastError          string              `json:"last_error"`

	ContextSummary        string             `json:"context_summary"`
	ContextTokenCount     int                `json:"context_token_count"`
	ContextTokenLimit     int                `json:"context_token_limit"`
	ContextShouldCompress bool               `json:"context_should_compress"`
	ContextNextNode       string             `json:"context_next_node"`
	CompressionEvents     []CompressionEvent `json:"compression_events"`
	HistorySummary        string             `json:"history_summary"`

	MemorySnapshot map[string]any `json:"memory_snapshot"`

	SessionID   string `json:"session_id"`
	SessionTurn int    `json:"session_turn"`

	Metadata map[string]any `json:"metadata,omitempty"`

	Recall []RecallItem `json:"recall,omitempty"`
}

// ---- 路径工具（对应 core/paths.py）----

// FindProjectRoot 从 start 向上查找包含 go.mod 的目录。
func FindProjectRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod found above %s", start)
		}
		dir = parent
	}
}

// DefaultWorkspace 创建并返回一个新的 workspace 目录。
func DefaultWorkspace(root string) (string, error) {
	base := filepath.Join(root, ".zzhjarvis", "workspaces")
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	name := "workspace-" + time.Now().Format("20060102-150405") + "-" + shortID()
	ws := filepath.Join(base, name)
	if err := os.MkdirAll(ws, 0o755); err != nil {
		return "", err
	}
	return ws, nil
}

// RuntimeDirName 是 workspace 内运行时目录的名字：checkpoints / traces / commands 都放在它下面。
const RuntimeDirName = ".zzhjarvis"

// LegacyRuntimeDirName 是改名前的运行时目录名，只在迁移时读取。
const LegacyRuntimeDirName = ".mokioclaw"

// RuntimeDir 返回 workspace 内的运行时目录路径（可继续拼子目录）。
// 首次访问时把改名前的 .mokioclaw 整体迁到 .zzhjarvis，旧断点与追踪记录不会丢；
// 新旧目录并存时不覆盖新目录，旧目录原样保留；迁移失败则继续用旧路径，保证存量可读。
func RuntimeDir(workspace string, parts ...string) string {
	runtimeRoot := filepath.Join(workspace, RuntimeDirName)
	legacyRoot := filepath.Join(workspace, LegacyRuntimeDirName)

	if _, err := os.Stat(legacyRoot); err == nil {
		if _, err := os.Stat(runtimeRoot); os.IsNotExist(err) {
			if err := os.Rename(legacyRoot, runtimeRoot); err != nil {
				// 迁移失败（跨盘、被占用等）：退回旧目录，旧数据仍可读。
				return filepath.Join(append([]string{legacyRoot}, parts...)...)
			}
		}
	}
	return filepath.Join(append([]string{runtimeRoot}, parts...)...)
}

// NewShortID 返回一个 6 位十六进制随机短 ID（工具、checkpoint 等处复用）。
func NewShortID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func shortID() string {
	return NewShortID()
}
