package harness

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// NodeUsage 是一个节点的模型调用汇总（token 为字符数/4 的近似值）。
type NodeUsage struct {
	Node      string
	Calls     int
	Failed    int
	PromptTok int   //输入token
	ComplTok  int   //输出token
	MS        int64 //总耗时毫秒
}

// ToolUsage 是一个工具的调用汇总。
type ToolUsage struct {
	Tool     string
	Calls    int
	Failures int
	MS       int64
}

// TraceReport 是一次任务的事后报告。
type TraceReport struct {
	TraceID     string
	Status      string
	StartedAt   time.Time
	FinishedAt  time.Time
	DurationMS  int64
	Events      int         //事件总行数
	LLM         []NodeUsage //所有LLM节点统计
	Tools       []ToolUsage
	Verdicts    []string //verifier校验结果（✓通过 / ✗不通过）
	Checkpoints int      // 保存了多少个checkpoint
}

// traceLine 对应 events.jsonl 的一行。
type traceLine struct {
	Seq   int            `json:"seq"`
	Type  string         `json:"type"`
	TS    time.Time      `json:"timestamp"`
	Event map[string]any `json:"event"`
}

// FindTraceDir 定位 trace 目录：id 可以是绝对路径、完整 trace-id、或 "latest"。
func FindTraceDir(root, id string) (string, error) {
	//如果 `id` 是绝对路径：直接判断里面有没有 `events.jsonl`，有就返回
	if filepath.IsAbs(id) {
		if info, err := os.Stat(filepath.Join(id, "events.jsonl")); err == nil && !info.IsDir() {
			return id, nil
		}
	}
	// 运行时目录是 <ws>\.zzhjarvis\traces\<trace-id>，所以中间还有一层 .zzhjarvis。
	// 早期版本可能把 traces 直接放在 ws 下，两种 pattern 都扫一遍，谁有 events.jsonl 认谁。
	patterns := []string{
		filepath.Join(root, ".zzhjarvis", "workspaces", "*", ".zzhjarvis", "traces", "*"),
		filepath.Join(root, ".zzhjarvis", "workspaces", "*", "traces", "*"),
	}
	var dirs []string
	for _, pattern := range patterns {
		m, err := filepath.Glob(pattern)
		if err != nil {
			return "", err
		}
		dirs = append(dirs, m...)
	}
	type cand struct {
		dir string
		mod time.Time
	}
	var pool []cand
	for _, d := range dirs {
		info, err := os.Stat(filepath.Join(d, "events.jsonl"))
		if err != nil {
			continue
		}
		base := filepath.Base(d)
		if id != "" && id != "latest" && !strings.EqualFold(base, id) {
			continue
		}
		pool = append(pool, cand{d, info.ModTime()})
	}
	if len(pool) == 0 {
		return "", fmt.Errorf("no trace found for %q under %s", id,
			filepath.Join(root, ".zzhjarvis", "workspaces"))
	}
	// 最新的排前面：他每次跑都生成新 id，记不住就用 latest
	sort.Slice(pool, func(i, j int) bool { return pool[i].mod.After(pool[j].mod) })
	return pool[0].dir, nil
}

// BuildReport 读 events.jsonl + summary.json 生成报告。
func BuildReport(root, id string) (*TraceReport, error) {
	dir, err := FindTraceDir(root, id)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(dir, "events.jsonl"))
	if err != nil {
		return nil, fmt.Errorf("open events.jsonl: %w", err)
	}
	defer f.Close()

	rep := &TraceReport{TraceID: filepath.Base(dir)}
	nodeByKey := map[string]*NodeUsage{}
	toolByKey := map[string]*ToolUsage{}
	//为什么是队列？同一个工具可以并行调用：先发 `tool_call`，后随机顺序返回 `tool_result`。
	//先进先出：拿到 result 时，取出队列头部的开始时间，算耗时。
	openCalls := map[string][]time.Time{} // 同名工具可能并行，必须用队列
	var nodeOrder, toolOrder []string

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var tl traceLine
		if err := json.Unmarshal([]byte(line), &tl); err != nil {
			continue // 单行坏掉不该让整份报告失败
		}
		rep.Events++
		if rep.StartedAt.IsZero() {
			rep.StartedAt = tl.TS
		}
		rep.FinishedAt = tl.TS

		if tl.Type != "custom_event" {
			continue
		}
		typ, _ := tl.Event["type"].(string)
		switch typ {
		case "llm_usage":
			//LLM调用结束事件：累加次数、耗时、prompt/补全token、失败标记
			node, _ := tl.Event["node"].(string)
			u := nodeByKey[node]
			if u == nil {
				u = &NodeUsage{Node: node}
				nodeByKey[node] = u
				nodeOrder = append(nodeOrder, node)
			}
			u.Calls++
			u.MS += int64(asNum(tl.Event["ms"]))
			u.PromptTok += int(asNum(tl.Event["prompt_chars"])) / 4
			u.ComplTok += int(asNum(tl.Event["completion_chars"])) / 4
			if b, _ := tl.Event["failed"].(bool); b {
				u.Failed++
			}

		case "tool_call":
			// 工具发起：记录开始时间，push进openCalls队列，calls+1
			name, _ := tl.Event["tool"].(string)
			openCalls[name] = append(openCalls[name], tl.TS)
			t := toolByKey[name]
			if t == nil {
				t = &ToolUsage{Tool: name}
				toolByKey[name] = t
				toolOrder = append(toolOrder, name)
			}
			t.Calls++

		case "tool_result":
			// 工具返回：取出队首时间算耗时；ok=false则失败计数+1
			name, _ := tl.Event["tool"].(string)
			if q := openCalls[name]; len(q) > 0 {
				toolByKey[name].MS += tl.TS.Sub(q[0]).Milliseconds()
				openCalls[name] = q[1:]
			}
			if ok, _ := tl.Event["ok"].(bool); !ok {
				if t := toolByKey[name]; t != nil {
					t.Failures++
				}
			}

		case "verifier_verdict":
			// 校验器判定：组装成 #N ✓/✗ 摘要，存入Verdicts
			passed, _ := tl.Event["passed"].(bool)
			reason, _ := tl.Event["reason"].(string)
			attempts := int(asNum(tl.Event["attempts"]))
			if attempts <= 0 {
				attempts = len(rep.Verdicts) + 1
			}
			mark := "✗"
			if passed {
				mark = "✓"
			}
			rep.Verdicts = append(rep.Verdicts, fmt.Sprintf("#%d %s %s", attempts, mark, shorten(reason, 120)))

		case "checkpoint_saved":
			// 保存快照，计数+1
			rep.Checkpoints++
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read events.jsonl: %w", err)
	}

	for _, k := range nodeOrder {
		rep.LLM = append(rep.LLM, *nodeByKey[k])
	}
	for _, k := range toolOrder {
		rep.Tools = append(rep.Tools, *toolByKey[k])
	}
	rep.DurationMS = rep.FinishedAt.Sub(rep.StartedAt).Milliseconds()

	// status 从 summary.json 取，比从事件猜更准
	if raw, err := os.ReadFile(filepath.Join(dir, "summary.json")); err == nil {
		var s struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(raw, &s) == nil {
			rep.Status = s.Status
		}
	}
	return rep, nil
}

// String 渲染成终端可读的报告。
func (r *TraceReport) String() string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("%s  status=%s  total≈%.1fs  events=%d\n",
		r.TraceID, dash(r.Status), float64(r.DurationMS)/1000, r.Events))
	var calls, failed int
	var ptok, ctok, ms int64
	for _, u := range r.LLM {
		calls += u.Calls
		failed += u.Failed
		ptok += int64(u.PromptTok)
		ctok += int64(u.ComplTok)
		ms += u.MS
	}
	b.WriteString(fmt.Sprintf("LLM   %d calls / prompt≈%.1fk tok / completion≈%.1fk tok / %.1fs\n",
		calls, float64(ptok)/1000, float64(ctok)/1000, float64(ms)/1000))
	for _, u := range r.LLM {
		extra := ""
		if u.Failed > 0 {
			extra = fmt.Sprintf("%d failed", u.Failed)
		}
		b.WriteString(fmt.Sprintf("  %-10s %d calls  %-8s  ≈%.1fk→%.1fk  %.1fs\n",
			u.Node, u.Calls, extra, float64(u.PromptTok)/1000, float64(u.ComplTok)/1000, float64(u.MS)/1000))
	}
	var tcalls, tfail int
	var tms int64
	for _, t := range r.Tools {
		tcalls += t.Calls
		tfail += t.Failures
		tms += t.MS
	}
	if tcalls > 0 {
		b.WriteString(fmt.Sprintf("TOOLS %d calls / %d failed / %.1fs\n", tcalls, tfail, float64(tms)/1000))
		for _, t := range r.Tools {
			b.WriteString(fmt.Sprintf("  %-10s %d calls  %d failed  %.1fs\n", t.Tool, t.Calls, t.Failures, float64(t.MS)/1000))
		}
	}
	if len(r.Verdicts) > 0 {
		b.WriteString("VERDICTS\n")
		for _, v := range r.Verdicts {
			b.WriteString("  " + v + "\n")
		}
	}
	b.WriteString(fmt.Sprintf("CHECKPOINTS %d\n", r.Checkpoints))
	return b.String()
}

func asNum(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	}
	return 0
}

func shorten(s string, max int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if len([]rune(s)) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "…"
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
