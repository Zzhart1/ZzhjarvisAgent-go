// Package webui 给 Zzhjarvis 提供一个本地网页控制台。
// 它把 workflow.Run 的事件流（event.Writer）转发成 SSE，前端只负责展示与提交任务，
// 真正的执行仍然完全走原有状态机，不引入第二套逻辑。
package webui

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"zzhjarvis/internal/cli"
	"zzhjarvis/internal/event"
	"zzhjarvis/internal/provider"
	"zzhjarvis/internal/state"
	"zzhjarvis/internal/workflow"
)

//go:embed index.html
var assets embed.FS

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// sseEvent 是推给前端的一条事件。text 复用 cli.Render，保证网页和终端看到的是同一句话。
type sseEvent struct {
	Seq  int             `json:"seq"`
	Type string          `json:"type"`
	Name string          `json:"name,omitempty"`
	Text string          `json:"text"`
	Data json.RawMessage `json:"data,omitempty"`
	Time string          `json:"time"`
}

type job struct {
	mu          sync.Mutex
	id          string
	task        string
	ws          string
	status      string // running | finished | failed | interrupted
	passed      bool
	attempts    int
	maxAttempts int
	verifier    string
	finalAnswer string
	errText     string
	started     time.Time
	ended       time.Time
	events      []sseEvent
	subs        map[chan sseEvent]struct{}
	cancel      context.CancelFunc
}

func (j *job) addEvent(e sseEvent) {
	j.mu.Lock()
	j.events = append(j.events, e)
	var chans []chan sseEvent
	for c := range j.subs {
		chans = append(chans, c)
	}
	j.mu.Unlock()
	for _, c := range chans {
		select {
		case c <- e:
		default: // 客户端太慢就丢这条，前端还能靠 /api/status 兜底
		}
	}
}

func (j *job) subscribe(ch chan sseEvent) []sseEvent {
	j.mu.Lock()
	defer j.mu.Unlock()
	hist := make([]sseEvent, len(j.events))
	copy(hist, j.events)
	if j.subs == nil {
		j.subs = map[chan sseEvent]struct{}{}
	}
	j.subs[ch] = struct{}{}
	return hist
}

func (j *job) unsubscribe(ch chan sseEvent) {
	j.mu.Lock()
	delete(j.subs, ch)
	j.mu.Unlock()
}

func (j *job) snapshot() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	return map[string]any{
		"id": j.id, "task": j.task, "workspace": j.ws, "status": j.status,
		"passed": j.passed, "attempts": j.attempts, "maxAttempts": j.maxAttempts,
		"verifier": j.verifier, "finalAnswer": j.finalAnswer, "error": j.errText,
		"startedAt": j.started.Format(time.RFC3339), "endedAt": j.ended.Format(time.RFC3339),
	}
}

// Server 是控制台的后端。同一时间只允许跑一个任务，避免多个 workflow 抢同一个 workspace。
type Server struct {
	root string
	mu   sync.Mutex
	jobs map[string]*job
	cur  *job
}

// Run 监听地址并阻塞。addr 支持 "7788"、"127.0.0.1:7788"、":7788"。
func Run(root, addr string) error {
	if err := os.Chdir(root); err != nil {
		return err
	}
	s := &Server{root: root, jobs: map[string]*job{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/run", s.handleRun)
	mux.HandleFunc("/api/stop", s.handleStop)
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/workspaces", s.handleWorkspaces)
	mux.HandleFunc("/api/jobs", s.handleJobs)
	mux.HandleFunc("/api/files", s.handleFiles)
	mux.HandleFunc("/api/file", s.handleFile)
	mux.HandleFunc("/api/raw", s.handleRaw)

	addr = normalizeAddr(addr)
	fmt.Println("控制台已启动: http://" + addr)
	fmt.Println("（Ctrl+C 退出；API_KEY 未配置时页面会给出提示）")
	return http.ListenAndServe(addr, mux)
}

func normalizeAddr(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "127.0.0.1" + addr
	}
	if !strings.Contains(addr, ":") {
		return "127.0.0.1:" + addr
	}
	return addr
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	page, err := assets.ReadFile("index.html")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

// handleConfig 让前端知道当前环境配没配好，避免点了运行才报错。
func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	provider.LoadEnv()
	apiKey := strings.TrimSpace(os.Getenv("API_KEY")) != ""
	tavily := strings.TrimSpace(os.Getenv("TAVILY_API_KEY")) != ""
	jsonOut(w, map[string]any{
		"root":        s.root,
		"apiKeySet":   apiKey,
		"tavilySet":   tavily,
		"model":       os.Getenv("MODEL"),
		"baseURL":     os.Getenv("BASE_URL"),
		"contextHint": "API_KEY 为空时任何任务都会失败",
	})
}

type runRequest struct {
	Task         string `json:"task"`
	Workspace    string `json:"workspace"`
	MaxAttempts  int    `json:"maxAttempts"`
	ApprovalMode string `json:"approvalMode"`
}

func (s *Server) handleRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "method not allowed")
		return
	}
	var req runRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json: "+err.Error())
		return
	}
	req.Task = strings.TrimSpace(req.Task)
	if req.Task == "" {
		writeErr(w, 400, "task is empty")
		return
	}
	if req.MaxAttempts <= 0 {
		req.MaxAttempts = 1
	}
	if req.ApprovalMode == "" {
		req.ApprovalMode = "auto"
	}

	client, err := provider.NewClient()
	if err != nil {
		writeErr(w, 400, fmt.Sprintf("配置错误: %v（请在 .env 里填 API_KEY 后重启控制台）", err))
		return
	}

	s.mu.Lock()
	if s.cur != nil && s.cur.snapshot()["status"] == "running" {
		s.mu.Unlock()
		writeErr(w, 409, "已有任务在运行，先停止或等待完成")
		return
	}
	id := state.NewShortID()
	wsAbs := ""
	if req.Workspace != "" {
		wsAbs = filepath.Join(s.root, ".zzhjarvis", "workspaces", filepath.Base(req.Workspace))
	}
	j := &job{
		id: id, task: req.Task, ws: wsAbs, status: "running",
		maxAttempts: req.MaxAttempts, started: time.Now(),
		subs: map[chan sseEvent]struct{}{},
	}
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	s.jobs[id] = j
	s.cur = j
	s.mu.Unlock()

	go s.runJob(ctx, j, client, req)

	jsonOut(w, map[string]any{"id": id})
}

func (s *Server) runJob(ctx context.Context, j *job, client *provider.Client, req runRequest) {
	writer := func(ev event.Event) {
		j.addEvent(toSSE(j, ev))
	}
	opts := workflow.Options{
		Task:           req.Task,
		Workspace:      j.ws,
		MaxAttempts:    req.MaxAttempts,
		ApprovalMode:   req.ApprovalMode,
		CheckpointMode: "light",
		TraceMode:      "on",
	}
	st, err := workflow.Run(ctx, client, opts, writer)

	j.mu.Lock()
	j.ended = time.Now()
	if j.ws == "" && st != nil && st.Runtime != nil {
		j.ws = st.Runtime.Workspace
	}
	switch {
	case err != nil:
		j.status = "failed"
		j.errText = err.Error()
	case ctx.Err() != nil:
		j.status = "interrupted"
	default:
		j.status = "finished"
	}
	if st != nil {
		j.passed = st.Passed
		j.attempts = st.Attempts
		j.verifier = st.VerifierSummary
		j.finalAnswer = st.FinalAnswer
		if st.Runtime != nil {
			j.ws = st.Runtime.Workspace
		}
	}
	errText := j.errText
	j.mu.Unlock()

	// 注意：addEvent 自己会加锁，必须在释放 j.mu 之后再调用，否则自锁。
	if errText != "" {
		j.addEvent(sseEvent{Type: "error", Name: "error", Text: "运行失败: " + errText, Time: time.Now().Format("15:04:05")})
	}
	final := cli.RenderFinal(st)
	if st == nil {
		final = "（没有拿到最终状态，请查看 traces）"
	}
	j.addEvent(sseEvent{Type: "final", Name: "final", Text: stripANSI(final), Time: time.Now().Format("15:04:05")})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	j := s.jobByID(id)
	if j == nil {
		writeErr(w, 404, "job not found")
		return
	}
	j.mu.Lock()
	cancel := j.cancel
	j.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	jsonOut(w, map[string]any{"ok": true})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	j := s.jobByID(id)
	if j == nil {
		writeErr(w, 404, "job not found")
		return
	}
	jsonOut(w, j.snapshot())
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	j := s.jobByID(r.URL.Query().Get("id"))
	if j == nil {
		writeErr(w, 404, "job not found")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := make(chan sseEvent, 128)
	hist := j.subscribe(ch)
	defer j.unsubscribe(ch)

	for _, e := range hist {
		writeSSE(w, e)
	}
	flusher.Flush()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e := <-ch:
			writeSSE(w, e)
			flusher.Flush()
		case <-heartbeat.C:
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func writeSSE(w io.Writer, e sseEvent) {
	b, _ := json.Marshal(e)
	fmt.Fprintf(w, "data: %s\n\n", b)
}

// handleWorkspaces 列出历史工作区，供前端下拉选择/回看。
func (s *Server) handleWorkspaces(w http.ResponseWriter, r *http.Request) {
	base := filepath.Join(s.root, ".zzhjarvis", "workspaces")
	entries, err := os.ReadDir(base)
	if err != nil {
		jsonOut(w, map[string]any{"workspaces": []any{}})
		return
	}
	type wsInfo struct {
		Name  string `json:"name"`
		Path  string `json:"path"`
		MTime string `json:"mtime"`
		Files int    `json:"files"`
	}
	out := make([]wsInfo, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		full := filepath.Join(base, e.Name())
		count := 0
		if fs, err := os.ReadDir(full); err == nil {
			for _, f := range fs {
				if !f.IsDir() {
					count++
				}
			}
		}
		out = append(out, wsInfo{Name: e.Name(), Path: full, MTime: info.ModTime().Format("2006-01-02 15:04"), Files: count})
	}
	sort.Slice(out, func(i, k int) bool { return out[i].MTime > out[k].MTime })
	jsonOut(w, map[string]any{"workspaces": out})
}

// handleJobs 暴露本次会话跑过的任务，供前端"历史任务"抽屉回看。
// 只保留内存里的 job：进程重启后列表清空，历史产物仍可从工作区下拉里翻。
func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	all := make([]*job, 0, len(s.jobs))
	for _, j := range s.jobs {
		all = append(all, j)
	}
	s.mu.Unlock()

	snaps := make([]map[string]any, 0, len(all))
	for _, j := range all {
		snaps = append(snaps, j.snapshot())
	}
	sort.Slice(snaps, func(i, k int) bool {
		si, _ := snaps[i]["startedAt"].(string)
		sk, _ := snaps[k]["startedAt"].(string)
		return si > sk
	})
	if len(snaps) > 100 {
		snaps = snaps[:100]
	}
	jsonOut(w, map[string]any{"jobs": snaps})
}

// handleRaw 直接吐工作区里的原文件，给前端 iframe 渲染 HTML/图片用。
// 仍走 resolveWSFile 的边界检查，不会把工作区外的文件读出去。
func (s *Server) handleRaw(w http.ResponseWriter, r *http.Request) {
	path, err := s.resolveWSFile(r.URL.Query().Get("ws"), r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		writeErr(w, 400, "not a readable file")
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, path)
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	dir, err := s.resolveWSFile(r.URL.Query().Get("ws"), r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	type entry struct {
		Name string `json:"name"`
		Dir  bool   `json:"dir"`
		Size int64  `json:"size"`
	}
	out := make([]entry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, entry{Name: e.Name(), Dir: e.IsDir(), Size: info.Size()})
	}
	sort.Slice(out, func(i, k int) bool {
		if out[i].Dir != out[k].Dir {
			return out[i].Dir
		}
		return out[i].Name < out[k].Name
	})
	jsonOut(w, map[string]any{"path": r.URL.Query().Get("path"), "entries": out})
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	path, err := s.resolveWSFile(r.URL.Query().Get("ws"), r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		writeErr(w, 400, "not a readable file")
		return
	}
	const limit = 256 << 10
	raw, err := os.ReadFile(path)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	truncated := false
	if len(raw) > limit {
		raw = raw[:limit]
		truncated = true
	}
	jsonOut(w, map[string]any{
		"path": r.URL.Query().Get("path"), "size": info.Size(),
		"content": string(raw), "truncated": truncated,
	})
}

// resolveWSFile 把 ws 名 + 相对路径收敛到 .zzhjarvis/workspaces 之下，拒绝越界。
func (s *Server) resolveWSFile(ws, rel string) (string, error) {
	if ws == "" {
		return "", fmt.Errorf("ws is required")
	}
	base := filepath.Join(s.root, ".zzhjarvis", "workspaces", filepath.Base(ws))
	info, err := os.Stat(base)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("unknown workspace: %s", ws)
	}
	p := filepath.Join(base, filepath.Clean("/"+rel))
	if p != base && !strings.HasPrefix(p, base+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes workspace")
	}
	return p, nil
}

func (s *Server) jobByID(id string) *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" && s.cur != nil {
		return s.cur
	}
	return s.jobs[id]
}

func toSSE(j *job, ev event.Event) sseEvent {
	j.mu.Lock()
	seq := len(j.events) + 1
	j.mu.Unlock()

	e := sseEvent{
		Seq:  seq,
		Type: ev.Type,
		Time: time.Now().Format("15:04:05"),
		Text: stripANSI(cli.Render(ev)),
	}
	if raw, err := json.Marshal(ev.Payload); err == nil {
		e.Data = raw
	}
	switch ev.Type {
	case "text_delta":
		e.Name = "text_delta"
		if p, ok := ev.Payload.(map[string]any); ok {
			if s, ok := p["text"].(string); ok {
				e.Text = s
			}
		}
	case "workspace":
		e.Name = "workspace"
		if p, ok := ev.Payload.(map[string]any); ok {
			if path, ok := p["path"].(string); ok {
				e.Text = "Workspace: " + path
			}
		}
	case "graph_event":
		e.Name = "graph_event"
	default:
		if p, ok := ev.Payload.(map[string]any); ok {
			if t, ok := p["type"].(string); ok {
				e.Name = t
			}
		}
	}
	if e.Text == "" && e.Name != "" {
		e.Text = "[" + e.Name + "]"
	}
	return e
}

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": msg})
}
