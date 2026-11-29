# Zzhjarvis Go




> 本 Go 版：`D:\ZzhjarvisAgent-go`

## 快速开始

```powershell
cd D:\ZzhjarvisAgent-go

# 1. 配置（复制 .env.example，填 DeepSeek 的 Key）
Copy-Item .env.example .env
#    编辑 .env：
#    API_KEY=sk-xxxx
#    MODEL=deepseek-chat
#    BASE_URL=https://api.deepseek.com/v1

# 2. 跑一个任务
go run . "帮我查阅明日方舟阿米娅，并编写一个 HTML 介绍人物"

# 3. 常用参数
go run . -approval-mode inline "需要审批的命令任务"   # 危险命令逐条人工确认
go run . -workspace .\my-ws "指定工作区"
go run . -resume -workspace <某工作区> "继续上次任务"   # 从断点恢复
go run . -max-attempts 5 "最多允许 5 轮验收"
```

### 网页控制台（`-ui`）

不想盯终端时，用内置的本地网页控制台提交任务、看事件流、直接翻产物：

```powershell
go build -o zzhjarvis.exe .
.\zzhjarvis.exe -ui 7788        # 打开 http://127.0.0.1:7788
```

- `-ui` 支持 `7788` / `:7788` / `127.0.0.1:7788` 三种写法，只监听本机回环地址。
- 页面上能做的：填任务 → 选尝试轮数 / 审批模式 / 工作区 → 运行 → 实时事件日志（与终端 `cli.Render` 同源）→ 右侧工作区文件树 + 文本预览。
- “历史任务”抽屉回看本次会话跑过的每个任务（点一下即重放它的事件流）；产物里的 `.html/.svg/图片` 可以切到“渲染”直接用 iframe 看，不用另开文件。抽屉数据在内存里，进程重启就清空。
- 同一时间只允许跑一个任务（第二个请求返回 409）；`.env` 改了要重启控制台才生效。
- 执行逻辑没有任何分叉：`webui` 只是把 `workflow.Run` 的 `event.Writer` 转成 SSE，产物仍落在 `.zzhjarvis/workspaces/`。

### 测试

```powershell
go test ./...    # 全部单元测试（不依赖 LLM）
go vet ./...
```

## 目录结构（Python → Go 对照）

| Go 文件 | 对应 Python 原版 | 职责 |
| --- | --- | --- |
| `main.go` | `mokioclaw/__main__.py` / CLI（Python 原版包名） | 入口、参数解析、Ctrl+C |
| `internal/workflow/workflow.go` | `graph/workflow.py` + `core/agent.py` | 图组装、状态机驱动、事件环绕 |
| `internal/nodes/nodes.go` | `graph/nodes.py` | 5 节点：planner / context_monitor / context_compressor / verifier / final + 意图路由 |
| `internal/agents/agents.go` | `agents/search_agent.py` `agents/code_agent.py` | 搜索/写码双专家 |
| `internal/tools/tools.go` | `tools/file_tools.py` `tools/grep_tool.py` `tools/todo_tool.py` `tools/notepad_tool.py` `tools/registry.py` | 文件/TODO/笔记工具与注册表 |
| `internal/tools/bash_tool.go` | `tools/bash.py` | 命令执行、规范化、审批、超时、截断 |
| `internal/tools/web_search.go` | `tools/web_search_tool.py` | Tavily 联网搜索 |
| `internal/provider/provider.go` | `providers/openai_provider.py` | 手写 HTTP 调 OpenAI 兼容接口 + .env 加载 |
| `internal/state/state.go` | `core/state.py` `graph/state.py` | 运行时与图状态 |
| `internal/event/event.go` | `core/agent.py` 的 yield 事件 | 统一事件模型 |
| `internal/loop/loop.go` | （LangGraph Agent 内部循环） | 通用 ReAct 循环 |
| `internal/memory/memory.go` | `core/memory.py` | 分层记忆（规则/工作/历史） |
| `internal/harness/harness.go` | `core/checkpoint.py` `core/trace.py` | 断点（light）+ 追踪 |
| `internal/approval/approval.go` | `core/approval.py` | 风险分类与危险拦截 |
| `internal/cli/cli.go` | `tui/`（简化版） | 事件流终端渲染 |
| `internal/webui/server.go` | （新增扩展） | 本地网页控制台：HTTP + SSE + 工作区文件浏览 |
| `internal/webui/index.html` | （新增扩展） | `go:embed` 单文件前端（白底黑字，无构建步骤） |

## 架构：LangGraph → 手写状态机

Python 版用 LangGraph 把节点连成图；Go 版没有 LangGraph，**手写了一个等价状态机**
（`workflow.runComplex`），反而更容易看清 LangGraph 在底层做了什么：

```
        ┌────────────────────────────────────────────────┐
        │                                                ▼
 START → intent_router ──workflow──► planner → context_monitor ──超限──► context_compressor
        │  │                                 ▲              │                │
        │  └─chat──► chat_responder → END    │              └──未超限──► verifier ◄──┘
        │                                    └──── fail(可重试) ────────┘
        └────────────► final → END
```

- 每个节点函数返回"下一个节点名"，`runComplex` 的 `switch` 就是图的边。
- 节点直接改共享的 `*state.GraphState`，不再需要 LangGraph 的 reducer。
- 意图路由决定"闲聊"走 chat_responder，"干活"走 5 节点工作流。

## 工具调用链（langchain → 手写）

模型返回 `tool_calls` → `loop.ReActLoop` 查注册表执行 → 结果以 `role:"tool"` 消息回填 →
再次交给模型，直到模型不再调用工具。全部用 `net/http` + `encoding/json` 实现，零第三方依赖。

## Harness（简化版）

- **审批**：`-approval-mode auto|inline|deny`。危险命令（`rm -rf` 等）直接拦截；
  风险命令（`pip install`、`curl`、`uvicorn` 等）按模式放行/逐条询问/全拒。
- **断点**：`light` 模式，在图节点切换时存 `checkpoint.json` + `RECOVERY.md` + 工作区清单，
  `-resume` 从断点继续。
- **追踪**：`events.jsonl` + `summary.json` + `timeline.md` 落在
  `<workspace>\.zzhjarvis\traces\<trace-id>\`。

> 断点与追踪统一落在 `<workspace>\.zzhjarvis\`（`checkpoints\`、`traces\`、`commands\`）。
> 旧版目录 `.mokioclaw\` 会在首次访问时由 `state.RuntimeDir` 整体迁移到新名字，存量断点不会丢。

## 与 Python 版的行为差异（已知）

1. **token 估算**：Python 用 tiktoken 精确分词；Go 版用 `字符数/4` 近似（对
   `MOKIO_CONTEXT_TOKEN_LIMIT` 的触发影响不大，主要为教学简化）。
2. **TUI 不在范围**：本版用终端逐行渲染事件（`internal/cli`），未移植 textual 交互界面。
3. **断点简化**：未做 git snapshot 与 strict 模式，恢复时保留原 max-attempts 配置。
4. **bash 规范化**：`python3→python`、`ls→dir`、`cat→type`、`grep→findstr /n`、
   `pwd→cd`、`tail -N file` 特殊处理；其余命令在 Windows 走 `cmd /C`。
5. **.env 查找**：从当前目录向上找 `.env`（不覆盖系统已有的同名环境变量）。

## 学习建议

1. 先读 `main.go` → `internal/workflow/workflow.go`，理解入口和状态机。
2. 再读 `internal/provider/provider.go`，看一个 LLM 调用如何手写。
3. 然后 `internal/nodes/nodes.go` 的五个节点，对照教程第 3、4 课。
4. 最后读 `internal/loop/loop.go` + `internal/tools/`，理解 ReAct 与工具沙箱。