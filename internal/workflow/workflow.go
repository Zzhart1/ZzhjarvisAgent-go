// Package workflow 实现图的组装与运行（对应 Python 版 graph/workflow.py + core/agent.py 的编排）。
package workflow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"zzhjarvis/internal/approval"
	"zzhjarvis/internal/event"
	"zzhjarvis/internal/harness"
	"zzhjarvis/internal/nodes"
	"zzhjarvis/internal/provider"
	"zzhjarvis/internal/rag"
	"zzhjarvis/internal/state"
)

// Options 是一次命令行运行的参数。
type Options struct {
	Task           string
	Workspace      string // 为空则自动创建
	Resume         bool
	MaxAttempts    int
	ApprovalMode   string // auto:自动，更具风险判断要不要确认| inline：每次都要确认 | deny：拒绝所有需要审批的高位调用
	CheckpointMode string // 是否保留中间断点 light：轻量保存，只保留关键状态，不存全部对话，省空间 | off：关闭断点，跑完不存checkpoint,不能续跑
	TraceMode      string //控制详细日志/追踪 on ：打印详细时间：模型思考，每一次调用工具，参数，返回结果| off：精简输出，只打印关键信息，跑起来干净一点
	KBIndex        string //为空则不启动检索，保持原行为
}

// Run 是完整入口：建 workspace → 意图路由 → 复杂工作流 → checkpoint/trace 环绕。
// 返回最终状态；错误只代表"硬失败"（如 LLM 不可用），业务失败会记录在状态里。
func Run(ctx context.Context, client *provider.Client, opts Options, writer event.Writer) (st *state.GraphState, err error) {
	if writer == nil {
		writer = func(event.Event) {}
	}

	// 1) 工作区
	//先找到项目根目录(go.mod)，再根据根目录创建工作区workspace.找不到就报错，说明这个不是正常的go项目
	root, err := state.FindProjectRoot(".")
	if err != nil {
		return nil, fmt.Errorf("cannot find project root (go.mod): %w", err)
	}
	rt := &state.Runtime{
		Workspace:          opts.Workspace,
		ReadFiles:          map[string]state.FileSnapshot{},
		ApprovalMode:       opts.ApprovalMode,
		ApprovalHandler:    approvalHandler(opts.ApprovalMode),
		BashDefaultTimeout: envInt("ZZHJARVIS_BASH_DEFAULT_TIMEOUT_SECONDS", 120),
		BashMaxTimeout:     envInt("ZZHJARVIS_BASH_MAX_TIMEOUT_SECONDS", 600),
		BashMaxOutputChars: envInt("ZZHJARVIS_BASH_MAX_OUTPUT_CHARS", 6000),
		CheckpointMode:     envOr("ZZHJARVIS_CHECKPOINT_MODE", opts.CheckpointMode),
		TraceMode:          envOr("ZZHJARVIS_TRACE_MODE", opts.TraceMode),
	}
	if rt.Workspace == "" {
		ws, err := state.DefaultWorkspace(root)
		if err != nil {
			return nil, fmt.Errorf("create workspace: %w", err)
		}
		rt.Workspace = ws
	}
	if err := os.MkdirAll(rt.Workspace, 0o755); err != nil {
		return nil, err
	}
	abs, _ := filepath.Abs(rt.Workspace)
	rt.Workspace = abs
	event.EmitWorkspace(writer, rt.Workspace)

	if opts.KBIndex != "" {
		ix, err := rag.Load(opts.KBIndex)
		if err != nil {
			event.EmitCustom(writer, map[string]any{"type": "kb_index_error", "path": opts.KBIndex, "error": err.Error()})
		} else {
			rt.KB = ix
			event.EmitCustom(writer, map[string]any{"type": "kb_index_loaded", "path": opts.KBIndex, "chunks": ix.N})
		}
	}

	// 2) 初始化graph状态(图状态)
	st = &state.GraphState{
		Task:              opts.Task,
		Runtime:           rt,
		MaxAttempts:       opts.MaxAttempts,
		ContextTokenLimit: envInt("ZZHJARVIS_CONTEXT_TOKEN_LIMIT", 400000),
		SessionID:         "session-" + state.NewShortID(),
		SessionTurn:       1,
		Metadata:          map[string]any{},
	}
	if rt.TraceMode == "on" {
		event.EmitCustom(writer, map[string]any{"type": "session_started", "session_id": st.SessionID, "workspace": rt.Workspace})
	}

	// checkpoint/trace 环绕
	status := "started"
	trace := harness.NewTraceRecorder(st.Task) //轨迹
	wrapped := func(ev event.Event) {
		trace.Record(ev)
		// 在图事件与关键自定义事件处存 checkpoint（light 模式）
		if ev.Type == "graph_event" {
			if p, ok := ev.Payload.(map[string]any); ok {
				for node := range p {
					harness.SaveCheckpoint(rt, st, "running", node, nil)
				}
			}
		}
		writer(ev)
	}

	// 3) 恢复模式：从 checkpoint 读状态
	//用户带-resume参数启动时，从磁盘读回上次保存的状态（任务，todo,消息，尝试次数），接着上次没跑完的继续
	if opts.Resume {
		loaded, err := harness.LoadResumeInputs(rt)
		if err != nil {
			return nil, err
		}
		st = loaded
		st.Runtime = rt
		event.EmitCustom(wrapped, map[string]any{"type": "resumed", "task": st.Task, "attempts": st.Attempts})
	}

	//defer兜底(无论出什么是都保存进度)
	defer func() {
		final := status
		if r := recover(); r != nil {
			final = "error"
			// recover 会吞掉 panic，如果返回值是匿名的，Run 就会返回 (nil, nil)：
			// 调用方以为成功，接着在 RenderFinal(nil) 上二次崩溃，真实原因被彻底掩盖。
			// 所以必须在这里把 panic 转成 error。
			err = fmt.Errorf("internal panic: %v", r)
		}
		harness.SaveCheckpoint(rt, st, final, "end", wrapped)
		trace.Finish(rt, final, st.FinalAnswer, wrapped)
	}()

	// 4) 意图路由（恢复模式跳过入口，直接继续工作流）
	if opts.Resume {
		status = runComplex(ctx, client, st, wrapped)
		if ctx.Err() != nil {
			status = "interrupted"
		}
		return st, nil
	}
	route := nodes.IntentRouterNode(ctx, client, st, wrapped)
	if route == "chat" {
		nodes.ChatResponderNode(ctx, client, st, wrapped)
		status = "finished"
		return st, nil
	}
	status = runComplex(ctx, client, st, wrapped)
	if ctx.Err() != nil {
		status = "interrupted"
	}
	return st, nil
}

// runComplex 驱动 5 节点状态机（对应 LangGraph 的图遍历）。
// planner->context_monitor->context_compressor(可能压缩)->verifier->final(verify结果不通过还会跳回planner重试)
func runComplex(ctx context.Context, client *provider.Client, st *state.GraphState, w event.Writer) string {
	node := "planner"
	for {
		select {
		case <-ctx.Done():
			return "interrupted"
		default:
		}
		switch node {
		case "planner":
			node = nodes.PlannerNode(ctx, client, st, w)
		case "context_monitor":
			node = nodes.ContextMonitorNode(st, w)
		case "context_compressor":
			node = nodes.ContextCompressorNode(ctx, client, st, w)
		case "verifier":
			node = nodes.VerifierNode(ctx, client, st, w)
		case "final":
			nodes.FinalNode(st, w)
			return "finished"
		default:
			return "error"
		}
	}
}

// approvalHandler 根据模式构造审批回调。
func approvalHandler(mode string) func(approval.Request) approval.Decision {
	return func(req approval.Request) approval.Decision {
		switch mode {
		case "deny":
			return approval.Decision{Approved: false, Reason: "approval mode = deny"}
		case "inline":
			fmt.Printf("\n[审批] 命令：%s\n原因：%s\n批准执行？[y/N] ", req.Command, req.RiskReason)
			var answer string
			_, _ = fmt.Scanln(&answer)
			answer = strings.TrimSpace(strings.ToLower(answer))
			if answer == "y" || answer == "yes" {
				return approval.Decision{Approved: true, Reason: "approved by user"}
			}
			return approval.Decision{Approved: false, Reason: "denied by user"}
		default: // auto
			return approval.Decision{Approved: true, Reason: "auto-approve"}
		}
	}
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return def
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

/*main.go 解析参数 → Options
    ↓
workflow.Run：
    ① 找项目根目录
    ② 建 Runtime（环境、审批、bash超时）
    ③ 建工作区（自动创建/恢复）
    ④ 建 GraphState（任务、token上限、会话ID）
    ⑤ 挂 checkpoint/trace 环绕（事件包装）
    ⑥ 意图路由（chat直接答 / workflow进状态机）
    ↓
runComplex 状态机：
    planner → context_monitor → (context_compressor) → verifier → final
    （verifier失败→回planner重试，直到maxAttempts）
    ↓
defer 兜底：无论结果/崩溃，保存checkpoint+trace
*/
