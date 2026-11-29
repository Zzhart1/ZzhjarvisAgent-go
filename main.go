// 入口：意图路由 → 5 节点工作流（planner → context_monitor → [compressor] → verifier → final）
//   - 搜索/写码双专家 + 全套工具 + 简化审批/断点/追踪 + 命令行。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"zzhjarvis/internal/cli"
	"zzhjarvis/internal/event"
	"zzhjarvis/internal/harness"
	"zzhjarvis/internal/provider"
	"zzhjarvis/internal/rag"
	"zzhjarvis/internal/state"
	"zzhjarvis/internal/webui"
	"zzhjarvis/internal/workflow"
)

func main() {
	//新建一个独立的参数解析器，名字叫zzhjarvis
	//如.\zzhjarvis.exe -max-attempts 1 '在工作区建 index.html，标题含 Hello'
	fs := flag.NewFlagSet("zzhjarvis", flag.ContinueOnError)

	//agent基础参数
	workspace := fs.String("workspace", "", "工作区目录（默认自动创建在 .zzhjarvis/workspaces/）")
	resume := fs.Bool("resume", false, "从指定 workspace 的 checkpoint 恢复")
	maxAttempts := fs.Int("max-attempts", 3, "验收失败后的最大尝试轮数")
	approvalMode := fs.String("approval-mode", "auto", "审批模式: auto | inline | deny")
	checkpointMode := fs.String("checkpoint-mode", "light", "断点模式: light | off")
	//控制详细日志/追踪
	traceMode := fs.String("trace-mode", "on", "追踪模式: on | off")

	// RAG 检索（本地题解库）
	kbDir := fs.String("kb-dir", "", "RAG 语料目录（*.txt 题面），配合 -kb-build 使用")
	kbIndex := fs.String("kb-index", "", "RAG 索引文件路径，非空则启用检索，例如 .zzhjarvis/kb/index.json")
	kbBuild := fs.Bool("kb-build", false, "建索引后退出（需要 -kb-dir 和 -kb-index）")
	kbQuery := fs.String("kb-query", "", "检索调试：传入查询串并打印 top5（需要 -kb-index），不启动模型")

	traceReport := fs.String("trace-report", "", "打印任务报告：传 trace-id 或 latest")

	// 网页控制台（不传任务时用它，见下方分发）
	uiAddr := fs.String("ui", "", "启动网页控制台并监听地址，例如 -ui 7788 或 -ui 127.0.0.1:7788")

	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}

	if *traceReport != "" {
		root, err := state.FindProjectRoot(".")
		if err != nil {
			fmt.Println("定位项目根目录失败:", err)
			os.Exit(1)
		}
		rep, err := harness.BuildReport(root, *traceReport)
		if err != nil {
			fmt.Println("生成报告失败:", err)
			os.Exit(1)
		}
		fmt.Println(rep.String())
		return
	}

	// 先加载 .env，保证各工具能读到 API_KEY / BASE_URL
	provider.LoadEnv()
	args := fs.Args()

	// ---- RAG 建索引 ----
	// 独立模式：只切块建索引，不启动工作流，用于验证语料切分质量。
	if *kbBuild {
		if *kbDir == "" || *kbIndex == "" {
			fmt.Println("-kb-build 需要同时给 -kb-dir 和 -kb-index")
			os.Exit(1)
		}
		ix, err := rag.Build(*kbDir, 800)
		if err != nil {
			fmt.Println("建索引失败:", err)
			os.Exit(1)
		}
		if err := ix.Save(*kbIndex); err != nil {
			fmt.Println("写索引失败:", err)
			os.Exit(1)
		}
		fmt.Printf("索引已写入 %s：%d 块 / 词表 %d / 平均长 %.1f\n", *kbIndex, ix.N, len(ix.DF), ix.AvgLen)
		return
	}

	// ---- RAG 检索调试 ----
	// 不走模型，直接看双路召回 + RRF 的结果，用来做命中率评测。
	if *kbQuery != "" {
		if *kbIndex == "" {
			fmt.Println("-kb-query 需要配合 -kb-index 使用")
			os.Exit(1)
		}
		ix, err := rag.Load(*kbIndex)
		if err != nil {
			fmt.Println("加载索引失败:", err)
			os.Exit(1)
		}
		hits := ix.Search(*kbQuery, 5)
		if len(hits) == 0 {
			fmt.Println("未命中任何片段")
			return
		}
		fmt.Printf("查询: %s（索引 %d 块）\n", *kbQuery, ix.N)
		for i, h := range hits {
			fmt.Printf("%d. %.4f  题%s %s  [%s]\n", i+1, h.Score, h.Problem, h.Title, h.Source)
		}
		return
	}

	// ---- 网页控制台 ----
	// 独立 HTTP 服务：提交任务后由 SSE 把 workflow 的事件流推给浏览器，执行逻辑与 CLI 完全一致。
	if strings.TrimSpace(*uiAddr) != "" {
		root, err := state.FindProjectRoot(".")
		if err != nil {
			fmt.Println("定位项目根目录失败:", err)
			os.Exit(1)
		}
		if err := webui.Run(root, *uiAddr); err != nil {
			fmt.Println("控制台启动失败:", err)
			os.Exit(1)
		}
		return
	}

	if len(args) == 0 {
		fmt.Println("用法: zzhjarvis [flags] \"任务描述\"")
		fmt.Println("  -workspace 指定工作区  -resume 从断点恢复  -max-attempts N")
		fmt.Println("  -approval-mode auto|inline|deny  -checkpoint-mode light|off  -trace-mode on|off")
		fmt.Println("      zzhjarvis -ui 7788            # 打开网页控制台 http://127.0.0.1:7788")
		fmt.Println("示例: zzhjarvis \"帮我查阅明日方舟阿米娅，并编写一个 HTML 介绍人物\"")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	//把事件渲染成带颜色的终端日志打印出来
	writer := func(ev event.Event) {
		if p, ok := ev.Payload.(map[string]any); ok {
			if typ, _ := p["type"].(string); typ == "text_delta" {
				if s, ok := p["text"].(string); ok {
					fmt.Print(s)
				}
				return
			}
		}
		if line := cli.Render(ev); line != "" {
			fmt.Println(line)
		}
	}

	// ---- 单任务模式 ----
	task := strings.Join(args, " ")
	client, err := provider.NewClient()
	if err != nil {
		fmt.Println("配置错误:", err)
		fmt.Println("请先创建 .env（可复制 .env.example 填写 API_KEY / MODEL / BASE_URL）。")
		os.Exit(1)
	}

	opts := workflow.Options{
		Task:           task,
		Workspace:      *workspace,
		Resume:         *resume,
		MaxAttempts:    *maxAttempts,
		ApprovalMode:   *approvalMode,
		CheckpointMode: *checkpointMode,
		TraceMode:      *traceMode,
		KBIndex:        *kbIndex,
	}
	st, runErr := workflow.Run(ctx, client, opts, writer)
	if runErr != nil {
		fmt.Println("\n运行失败:", runErr)
		os.Exit(1)
	}
	fmt.Print(cli.RenderFinal(st))
	if ctx.Err() != nil {
		fmt.Println("\n(已中断。可用 -resume 从断点继续。)")
	}
}
