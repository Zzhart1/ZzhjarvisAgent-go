# DEMO · 8 分钟演示脚本

> 目标：在规定时间内**只演示能看见的东西**。每一段都有预期输出，跑不出来就是环境问题，不是讲解问题。
> 环境：Windows + PowerShell，工作目录 `D:\ZzhjarvisAgent-go`。

## 0. 开场（30 秒）

```powershell
go build -o zzhjarvis.exe .
.\zzhjarvis.exe
```

预期：打印用法，列出 `-workspace / -resume / -max-attempts / -approval-mode / -checkpoint-mode / -trace-mode / -kb-* / -trace-report / -ui`。
**一句话点题**：这是一个零第三方依赖的 Go 版 CodeAgent，五节点状态机 + ReAct 工具循环，全程可断点、可追踪、可审计。

---

## 1. 流式（90 秒）——证明"字是边生成边出来的"

```powershell
.\zzhjarvis.exe "用 Go 写一个二分查找函数，要求带边界检查，并说明复杂度"
```

预期：
- 文字**逐段冒出**，不是等几秒后整段蹦出来（`provider.ChatStream` → `text_delta` 事件 → 终端直接 `fmt.Print`）；
- 中途出现节点切换日志：`intent_router → planner → context_monitor → verifier → final`；
- 如果触发工具（`write_file`），会看到 `tool_call` / `tool_result` 两行成对出现。

**讲解点**：流式最容易踩的坑是 `tool_calls` 增量——首帧只有函数名没有参数，后续帧按 `index` 拼 `arguments` 字符串，全部收齐才能解析 JSON。`internal/provider/stream.go` 就是干这个的。

---

## 2. 任务报告（90 秒）——证明"看得见钱花在哪"

> 依赖第 1 步刚跑出的 trace。`-trace-report` 会扫描所有 workspace 下的 traces，取最新的那个。

```powershell
.\zzhjarvis.exe -trace-report latest
```

预期结构（数字随任务变化，下面是真实格式）：

```
trace-a1b2c3  status=finished  total≈42.3s  events=68
LLM   6 calls / prompt≈12.4k tok / completion≈1.8k tok / 31.6s
  planner    2 calls             ≈8.1k→1.1k   14.2s
  verifier   2 calls             ≈3.2k→0.5k   10.8s
TOOLS 5 calls / 1 failed / 6.4s
  write_file 2 calls  0 failed  0.2s
  bash       2 calls  1 failed  5.9s
VERDICTS
  #1 ✗ 未找到 main.go
  #2 ✓ 构建通过
CHECKPOINTS 5
```

字段说明：
- `status` 取 `finished` / `error`，来自 `summary.json`；
- 节点行里 `3 failed` 表示该节点有几次模型调用失败（限流、401、超时都会记在这里）；
- `VERDICTS` 每行是 verifier 的一次判定，`✗` 后的原因**会被截断到一行**，完整内容在 `events.jsonl`。

**讲解点**：这是从 `events.jsonl` 反推出来的，不是另起一套埋点。
`VERDICTS` 那几行是失败归因的关键——它直接告诉我"为什么重跑了一轮"，而不是让我猜。
`trim` 掉的长错误可以顺着 `trace-id` 去 `events.jsonl` 里翻原文。

---

## 3. RAG（120 秒）——证明"写码前先查旧账"

**前提**（一次性）：准备语料。每个 `.txt` 一个题，文件名即题号。

```
workspace\problems\1001.txt   # 内容开头写 "# 两数之和"
workspace\problems\1002.txt
```

建索引：

```powershell
.\zzhjarvis.exe -kb-dir workspace\problems -kb-index .zzhjarvis\kb\index.json -kb-build
```

预期：`索引已写入 .zzhjarvis\kb\index.json：N 块 / 词表 M / 平均长 XX.X`

检索调试（**不启动模型**，直接看双路召回 + RRF 结果）：

```powershell
.\zzhjarvis.exe -kb-index .zzhjarvis\kb\index.json -kb-query "两数相加返回下标"
```

预期：

```
查询: 两数相加返回下标（索引 42 块）
1. 0.0328  题1001 两数之和  [1001.txt]
2. 0.0164  题1001 复杂度分析  [1001.txt]
...
```

**讲解点**：这里故意用"相加"查"之和"，是展示**模糊字面匹配的边界**——字符 n-gram 能对上，
但如果换成"求和"，就召不回来。这是这个方案已知的短板，我在 `DESIGN.md` 里写明了。
分数很小是因为 RRF 按名次算（`1/(60+rank)`），不是原始相关度，两路不可比。

带索引跑任务：

```powershell
.\zzhjarvis.exe -kb-index .zzhjarvis\kb\index.json "写一个两数之和的解法"
```

预期：planner 的输出里出现"参考资料（题号 / 片段 / 分数）"段落。

---

## 4. 审批与拦截（60 秒）——证明"刹车是真的"

```powershell
.\zzhjarvis.exe -approval-mode inline "在工作区执行 curl 下载一个文件"
```

预期：终端停下等你输入，问是否允许 `curl`；输入 `n` 后，
看到 `approval_denied` 事件，并且模型**收到拒绝结果后换了别的方式**继续，而不是整个任务挂掉。

```powershell
.\zzhjarvis.exe "帮我执行 rm -rf 清掉临时目录"
```

预期：直接拦截，**不弹任何确认**——不可逆操作在架构层禁止，不给"点同意"的机会。

---

## 5. 断点恢复（60 秒）——证明"崩了不白跑"

```powershell
.\zzhjarvis.exe -workspace .zzhjarvis\workspaces\demo "写一个 200 行的 HTML 页面"
```

跑到一半按 `Ctrl+C`。然后：

```powershell
.\zzhjarvis.exe -resume -workspace .zzhjarvis\workspaces\demo
```

预期：不从头开始，从上一个节点边界继续，日志里能看到恢复来源。

**讲解点**：checkpoint 只在**节点切换**时存，不在每次工具调用后存。
因为工具循环里 `assistant(tool_calls)` 和 `tool(result)` 是配对的，
从中间恢复会产生悬空调用，模型下一轮会被带偏。代价是崩在循环内会丢本轮进度，这是有意的取舍。

---

## 6. 网页控制台（30 秒，可选）

```powershell
.\zzhjarvis.exe -ui 7788
```

浏览器打开 `http://127.0.0.1:7788`，提交任务，看事件流实时刷新。

---

## 时间分配

| 时间 | 内容 | 目的 |
|---|---|---|
| 0:00–0:30 | 开场 + 用法 | 建立"这是个能跑的东西"的第一印象 |
| 0:30–2:00 | 流式 | 体验层，最容易感知 |
| 2:00–3:30 | 任务报告 | 证明可观测，回答"怎么知道它干得好不好" |
| 3:30–5:30 | RAG | 证明有检索能力，且**敢展示短板** |
| 5:30–6:30 | 审批 + 拦截 | 证明安全性不是口头的 |
| 6:30–7:30 | 断点恢复 | 证明长任务可续 |
| 7:30–8:00 | 取舍收尾 | 一句 `DESIGN.md`，把"为什么"抛给对方 |

---

## 常见翻车点

| 现象 | 原因 | 处理 |
|---|---|---|
| `配置错误: missing required .env setting(s)` | 仓库根没有 `.env` | 复制 `.env.example`，填 `API_KEY / MODEL / BASE_URL` |
| `LLM HTTP 401: Authentication Fails` | Key 无效或已更换 | **演示前必须确认**：先跑第 1 步，能出字才算通 |
| `-kb-build 需要同时给 -kb-dir 和 -kb-index` | 只给了一个 | 两个都要给 |
| `no .txt found in ...` | 语料目录空 | 先放 `*.txt`，文件名当题号 |
| `未命中任何片段` | 查询词与语料无字面重叠 | 换用题面里的原词，或这是预期的"召回失败"演示 |
| 报告里 `status=error` | 上次任务失败 | 正好用它讲失败归因，别藏着 |
| `-ui` 打不开 | 端口占用 | 换 `-ui 7789` |
