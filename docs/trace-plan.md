# 全链路追踪改造规划（Zzhjarvis）

目标：让一次任务运行结束后，能用一条命令回答三个问题——**总共花了多久、token 花在哪、为什么失败**。不上 OTel SDK，保住“零第三方依赖”。

## 一、现状盘点（已核对代码）

| 已有 | 位置 |
| --- | --- |
| 事件全量落盘 `events.jsonl`（seq / type / timestamp / payload） | `harness.go: Record` |
| 运行摘要 `summary.json` | `harness.go: Finish` |
| 人读时间线 `timeline.md`（序号 + 时间 + 事件类型） | `harness.go: renderTimeline` |
| 工具事件带 `tool` / `args` / `ok` / `node` | `loop.go:50-79` |
| 节点更新事件 `graph_event` | `event.go: EmitGraph` |

| 缺口 | 说明 |
| --- | --- |
| 无 token 用量 | `provider.go` 响应结构里没有 `usage` 字段，模型回了多少 token 根本没解析 |
| 无耗时分解 | summary 没有 `duration_ms`；timeline 只有绝对时间戳，看不出哪一步慢 |
| `failed_tool_calls` 计算错误 | `Finish` 里用 `Counts["tool_result"] - Counts["tool_call"]`，两个计数通常相等，结果恒为 0 / 负数 |
| `node_visits` 名不符实 | 统计的是 custom_event 的 `type` 计数，`graph_event` 未计入 |
| 无失败归因 | verifier 的 `VerificationChecks`、`LastError`、`Attempts` 都没进 summary |
| 未上报 | 无 OTLP 导出 |

## 二、P0 补数据（约 1 天）

改三处，全部是增量字段，不动现有调用方。

1. `internal/provider/provider.go`
   - 响应结构新增 `Usage { PromptTokens, CompletionTokens, TotalTokens int }`，JSON tag 对应 OpenAI 的 `usage`。
   - `Chat` 返回时把 `usage` 填进响应体（DeepSeek 等 OpenAI 兼容服务都会返回该字段）。

2. `internal/loop/loop.go`
   - 每次 `client.Chat` 前后打时间差，发一个新事件：
     `{"type":"llm_usage","node":node,"prompt_tokens":..,"completion_tokens":..,"latency_ms":..}`
   - 位置：`resp, err := client.Chat(...)` 之后（第 44 行 `all = append` 之前）。

3. `internal/harness/harness.go`
   - `failed_tool_calls` 改为遍历事件里 `type=="tool_result" && ok==false` 的条数。
   - `node_visits` 改为统计 `graph_event` 的节点名。
   - summary 增加：`duration_ms`、`attempts`、`failed_node`、`verifier_checks`、`last_error`。

**验收**：跑一题，`summary.json` 里 `duration_ms` 与实际相符、`total_tokens` 非 0；故意让一次工具返回 `ok:false`，`failed_tool_calls` 必须为 1（不是 0）。

## 三、P1 任务报告 + CLI（约 1 天）

新建 `internal/harness/report.go`：

```
type TraceReport struct {
    TraceID, Task, Status string
    DurationMs            int64
    NodeSpans             []Span      // 每个节点的进入/离开/停留
    LLMCalls              int
    TotalTokens           int
    AvgLatencyMs          int64
    ToolCalls, ToolFails  int
    SlowestTools          []ToolStat
    VerifierChecks        []state.VerificationCheck
    Attempts              int
    FailureReason         string      // 第一个失败点：节点 + 工具 + 原因
}
func BuildReport(traceDir string) (*TraceReport, error)
```

`main.go` 加参数 `-trace-report <trace-id|latest>`，`cli.go` 渲染成表格；同时把 `report.md` 写回 trace 目录。

**验收**：一条命令输出 5 类数字；能直接说出“第 2 轮 verifier 因 `compile_failed` 未通过，最慢一步是 `run_bash` 12.4s”。

## 四、P2 OTLP 上报（可选，约 1 天，仍然零依赖）

新建 `internal/harness/otlp.go`：把 `TraceReport` 转成 OTLP/HTTP 的 JSON（NDJSON），`POST` 到 `-otel-endpoint`。不引入 `go.opentelemetry.io/otel`。

- 失败只打 warn，绝不影响主流程；
- 本地看效果：`docker run -p 16686:16686 jaegertracing/all-in-one`。

**验收**：Jaeger UI 里能看到这次任务的一条 trace，至少含根 span + 每个节点 span。

## 五、P3 任务回放（可选，半天）

`-ui` 增加“历史任务”页：读 `events.jsonl` 按 `seq` 渲染时间线，工具调用可展开看参数与结果。数据已存在，只差渲染。

## 六、排期与顺序

| 阶段 | 内容 | 工期 | 独立性 |
| --- | --- | --- | --- |
| P0 | 补 usage / 耗时 / 修计数 | 1 天 | 必须先做，后面全靠它 |
| P1 | report.go + CLI | 1 天 | 依赖 P0 |
| P2 | 手写 OTLP | 1 天 | 依赖 P1，可跳过 |
| P3 | webui 回放 | 0.5 天 | 独立 |

## 七、简历与面试用法

一句话版本：

> 基于自研事件流实现任务级追踪与失败归因，输出 Token、耗时、工具调用明细与 verifier 失败原因，并以手写 OTLP 上报兼容 OpenTelemetry collector，全程零第三方依赖。

面试要能答的三问：

1. 为什么不用 OTel SDK？—— 会引入十余个传递依赖，破坏零依赖的构建；OTLP 只是 HTTP + JSON，手写更能说明懂协议。
2. 你怎么定位“这次为什么跑了 5 轮”？—— 看 `failed_node` + `verifier_checks` + 每轮 `llm_usage` 的 token 增长，能判断是拆解错了还是工具错了。
3. 现在这套统计有什么坑？—— 原来的 `failed_tool_calls` 用计数相减是错的，改成按 `tool_result.ok` 统计；这类“指标本身算错”比功能缺失更容易误导决策。
