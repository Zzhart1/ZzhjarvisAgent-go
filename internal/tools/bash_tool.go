package tools

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"zzhjarvis/internal/approval"
	"zzhjarvis/internal/event"
	"zzhjarvis/internal/state"
)

// bashResult 是 bash 工具返回给模型的结果结构。
type bashResult struct {
	OK           bool   `json:"ok"`
	Stdout       string `json:"stdout,omitempty"`
	Stderr       string `json:"stderr,omitempty"`
	ExitCode     int    `json:"exit_code,omitempty"` //程序退出，0=成功，非0=失败
	TimedOut     bool   `json:"timed_out,omitempty"`
	Denied       bool   `json:"denied,omitempty"`
	RiskReason   string `json:"risk_reason,omitempty"` //风险原因
	Background   bool   `json:"background,omitempty"`  //是否后台跑
	PID          int    `json:"pid,omitempty"`         //后台进程id
	StdoutFile   string `json:"stdout_file,omitempty"` //输出保存的文件路径
	StderrFile   string `json:"stderr_file,omitempty"`
	ExitCodeFile string `json:"exit_code_file,omitempty"`
}

// wordReplacer 做词边界替换（python3 -> python 等）。
// 单词替换器
func wordReplacer(input string, repl map[string]string) string {
	for from, to := range repl {
		re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(from) + `\b`)
		input = re.ReplaceAllString(input, to)
	}
	return input
}

//在命令字符串里，**精准替换完整单词，不会误替换别的单词里面的片段，大小写不敏感**，专门给跨平台命令翻译用。

// 常见 Unix 写法的正则，供 normalizeCommand 复用。
var (
	reTail  = regexp.MustCompile(`^tail\s+-(\d+)\s+(.+)$`)
	reHead  = regexp.MustCompile(`^head\s+-(\d+)\s+(.+)$`)
	reLs    = regexp.MustCompile(`^(?:ls|ll)\b\s*(.*)$`)
	reCat   = regexp.MustCompile(`^cat\s+(.+)$`)
	reGrep  = regexp.MustCompile(`^grep\s+((?:-[A-Za-z]+\s+)*)(.+)$`)
	reRm    = regexp.MustCompile(`^rm\s+((?:-[A-Za-z]+\s+)*)(.+)$`)
	reMkdir = regexp.MustCompile(`^mkdir\s+((?:-[A-Za-z]+\s+)*)(.+)$`)
	reMv    = regexp.MustCompile(`^mv\s+(.+)$`)
	reCp    = regexp.MustCompile(`^cp\s+((?:-[A-Za-z]+\s+)*)(.+)$`)
)

// splitQuoted 按空白切分，但保留引号内的整体（'a b' / "a b"）。
func splitQuoted(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		if q := s[i]; q == '"' || q == '\'' {
			i++
			start := i
			for i < len(s) && s[i] != q {
				i++
			}
			out = append(out, s[start:i])
			if i < len(s) {
				i++
			}
			continue
		}
		start := i
		for i < len(s) && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		out = append(out, s[start:i])
	}
	return out
}

// psQuote 拼 PowerShell 单引号字符串（内部单引号翻倍即可转义）。
func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// translateToPowerShell 把模型常用的 Unix 命令改写成 PowerShell 等价写法。
// 关键点：不能只换命令名不换参数——grep -i 翻成 findstr /n -i 会被 findstr 直接拒掉。
func translateToPowerShell(cmd string, workspace string) string {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "pwd" || trimmed == "cd" {
		return "(Get-Location).Path"
	}
	// cd /workspace [&& rest]
	if strings.HasPrefix(trimmed, "cd /workspace") {
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "cd /workspace"))
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "&&"))
		out := "Set-Location -LiteralPath " + psQuote(workspace)
		if rest != "" {
			out += "; " + translateToPowerShell(rest, workspace)
		}
		return out
	}
	// tail -N file 走内部实现，避免依赖外部命令
	if m := reTail.FindStringSubmatch(trimmed); m != nil {
		return "tail_native " + m[1] + " " + strings.Trim(m[2], "\"'")
	}
	if m := reHead.FindStringSubmatch(trimmed); m != nil {
		return "Get-Content -LiteralPath " + psQuote(strings.Trim(m[2], "\"'")) + " -TotalCount " + m[1]
	}
	// ls / ll：丢掉 -l -a 这类 Unix 参数，-a 对应 -Force
	if m := reLs.FindStringSubmatch(trimmed); m != nil {
		out := "Get-ChildItem"
		for _, tok := range splitQuoted(m[1]) {
			if strings.HasPrefix(tok, "-") {
				if strings.ContainsAny(tok, "aA") {
					out += " -Force"
				}
				continue
			}
			out += " -LiteralPath " + psQuote(tok)
		}
		return out
	}
	// cat：支持多文件
	if m := reCat.FindStringSubmatch(trimmed); m != nil {
		var parts []string
		for _, tok := range splitQuoted(m[1]) {
			if strings.HasPrefix(tok, "-") {
				continue
			}
			parts = append(parts, "Get-Content -LiteralPath "+psQuote(tok))
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; ")
		}
	}
	// grep：Select-String；-i 默认就忽略大小写，-c 转成 .Count
	if m := reGrep.FindStringSubmatch(trimmed); m != nil {
		flags := m[1]
		toks := splitQuoted(m[2])
		if len(toks) > 0 {
			pattern := toks[0]
			out := "Select-String -Pattern " + psQuote(pattern)
			if files := toks[1:]; len(files) > 0 {
				quoted := make([]string, 0, len(files))
				for _, f := range files {
					quoted = append(quoted, psQuote(f))
				}
				out = "Select-String -Path " + strings.Join(quoted, ",") + " -Pattern " + psQuote(pattern)
			}
			if strings.Contains(flags, "c") {
				out = "(" + out + ").Count"
			}
			return out
		}
	}
	// rm：删除临时文件/scratch 目录。-f 忽略不存在，-r 递归
	if m := reRm.FindStringSubmatch(trimmed); m != nil {
		flags := m[1]
		var paths []string
		for _, tok := range splitQuoted(m[2]) {
			if strings.HasPrefix(tok, "-") {
				continue
			}
			paths = append(paths, psQuote(tok))
		}
		if len(paths) > 0 {
			out := "Remove-Item -LiteralPath " + strings.Join(paths, ",")
			if strings.ContainsAny(flags, "rR") {
				out += " -Recurse"
			}
			// rm -f 的语义是"不存在也不报错"，对应 -Force + -ErrorAction SilentlyContinue
			if strings.Contains(flags, "f") {
				out += " -Force -ErrorAction SilentlyContinue"
			}
			return out
		}
	}
	// mkdir -p
	if m := reMkdir.FindStringSubmatch(trimmed); m != nil {
		var paths []string
		for _, tok := range splitQuoted(m[2]) {
			if strings.HasPrefix(tok, "-") {
				continue
			}
			paths = append(paths, psQuote(tok))
		}
		if len(paths) > 0 {
			return "New-Item -ItemType Directory -Force -Path " + strings.Join(paths, ",") + " | Out-Null"
		}
	}
	// mv / cp
	if m := reMv.FindStringSubmatch(trimmed); m != nil {
		toks := splitQuoted(m[1])
		if len(toks) >= 2 {
			return "Move-Item -LiteralPath " + psQuote(toks[0]) + " -Destination " + psQuote(toks[len(toks)-1])
		}
	}
	if m := reCp.FindStringSubmatch(trimmed); m != nil {
		toks := splitQuoted(m[2])
		if len(toks) >= 2 {
			return "Copy-Item -LiteralPath " + psQuote(toks[0]) + " -Destination " + psQuote(toks[len(toks)-1])
		}
	}
	return trimmed
}

// 翻译命令（大模型习惯输出 Linux 命令，而 Windows 上实际走 PowerShell）
func normalizeCommand(command string, workspace string) string {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return cmd
	}
	if isUnix() {
		return cmd
	}
	cmd = translateToPowerShell(cmd, workspace)
	// Windows PowerShell 5.1 不支持 &&，换成分号；配合 $ErrorActionPreference=Stop，行为接近。
	cmd = strings.ReplaceAll(cmd, " && ", "; ")
	return wordReplacer(cmd, map[string]string{
		"python3": "python",
		"pip3":    "pip",
	})
}

// runBash
func runBash(args map[string]any, rt *state.Runtime, w event.Writer) (map[string]any, error) {
	command := argString(args, "command")
	if strings.TrimSpace(command) == "" {
		return map[string]any{"ok": false, "error": "command is required"}, nil
	}
	timeout := argInt(args, "timeout_seconds", rt.BashDefaultTimeout)
	if timeout > rt.BashMaxTimeout {
		timeout = rt.BashMaxTimeout
	}
	background := false
	if v, ok := args["run_in_background"].(bool); ok {
		background = v
	}

	// 1) 危险命令直接拦截
	if approval.IsDangerous(command) {
		event.EmitCustom(w, map[string]any{"type": "bash_blocked", "command": command})
		return map[string]any{"ok": false, "error": "command blocked: matches dangerous pattern"}, nil
	}

	// 2) 风险命令走审批
	reason := approval.ClassifyRisk(command)
	if reason != "" {
		req := approval.Request{ID: shortID(), Command: command, RiskReason: reason, ToolName: "run_bash"}
		event.EmitCustom(w, map[string]any{"type": "approval_requested", "id": req.ID, "command": command, "risk_reason": reason})
		decision := approval.Decision{Approved: false, Reason: "no approval handler configured"}
		if rt.ApprovalHandler != nil {
			decision = rt.ApprovalHandler(req)
		}
		if !decision.Approved {
			event.EmitCustom(w, map[string]any{"type": "approval_denied", "id": req.ID, "command": command, "reason": decision.Reason})
			return map[string]any{
				"ok":          false,
				"denied":      true,
				"risk_reason": reason,
				"error":       fmt.Sprintf("command requires approval and was denied: %s (%s)", command, reason),
			}, nil
		}
		event.EmitCustom(w, map[string]any{"type": "approval_granted", "id": req.ID, "command": command})
	}

	//处理tail特殊标记
	normalized := normalizeCommand(command, rt.Workspace)
	// tail_native 是内部标记：直接读取文件末尾
	if strings.HasPrefix(normalized, "tail_native ") {
		return runTailNative(normalized, rt)
	}

	// 3) 执行
	cmdCtx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	exe := "powershell"
	argsList := []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodePowerShell(scriptForPowerShell(normalized))}
	if isUnix() {
		exe = "/bin/sh"
		argsList = []string{"-c", normalized}
	}
	cmd := exec.CommandContext(cmdCtx, exe, argsList...)
	cmd.Dir = rt.Workspace

	// 输出重定向到文件（避免超长输出撑爆上下文）
	outDir := state.RuntimeDir(rt.Workspace, "commands", "CMD_"+shortID())
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	stdoutPath := filepath.Join(outDir, "stdout.txt")
	stderrPath := filepath.Join(outDir, "stderr.txt")
	exitPath := filepath.Join(outDir, "exit_code.txt")
	stdoutFile, err := os.Create(stdoutPath)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	defer stdoutFile.Close()
	stderrFile, err := os.Create(stderrPath)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	defer stderrFile.Close()
	cmd.Stdout = stdoutFile
	cmd.Stderr = stderrFile

	//分支：后台运行run_in_background
	if background {
		if err := cmd.Start(); err != nil {//启动进程（不等待，启动成功就返回）
			return map[string]any{"ok": false, "error": fmt.Sprintf("failed to start: %v", err)}, nil
		}
		_ = os.WriteFile(exitPath, []byte("running"), 0o644)
		go func() {
			_ = cmd.Wait()//在这里等待，进程不结束，就一直等待
			//进程结束，写入退出码到文件
			_ = os.WriteFile(exitPath, []byte(strconv.Itoa(cmd.ProcessState.ExitCode())), 0o644)
		}()
		return map[string]any{
			"ok":             true,
			"background":     true,
			"pid":            cmd.Process.Pid,
			"stdout_file":    stdoutPath,
			"stderr_file":    stderrPath,
			"exit_code_file": exitPath,
		}, nil
	}

	//前后台都走这里，前台等待执行完毕
	start := time.Now()
	err = cmd.Run()
	timedOut := false
	if err != nil {
		if cmdCtx.Err() == context.DeadlineExceeded {
			timedOut = true
		} else if exitErr, ok := err.(*exec.ExitError); ok {
			_ = os.WriteFile(exitPath, []byte(strconv.Itoa(exitErr.ExitCode())), 0o644)
		}
	} else {
		_ = os.WriteFile(exitPath, []byte("0"), 0o644)
	}

	stdoutText := truncate(readFileText(stdoutPath), rt.BashMaxOutputChars)
	stderrText := truncate(readFileText(stderrPath), rt.BashMaxOutputChars)
	elapsed := time.Since(start)

	result := map[string]any{
		"ok":               err == nil && !timedOut,
		"stdout":           stdoutText,
		"stderr":           stderrText,
		"exit_code":        cmd.ProcessState.ExitCode(),
		"timed_out":        timedOut,
		"duration_seconds": elapsed.Seconds(),
		"stdout_file":      stdoutPath,
		"stderr_file":      stderrPath,
	}
	return result, nil
}

// 自己实现 tail：读取文件，按换行分割，取最后 N 行。
// Windows 没有 tail 命令，所以单独写这个逻辑，跨平台统一。
// /Linux:tail -N 文件名(用来读取文件的最后N行内容),Windows 系统本身没有 `tail` 这个命令，所以代码单独写这个函数，用来读取文件最后 N 行。
func runTailNative(normalized string, rt *state.Runtime) (map[string]any, error) {
	parts := strings.Fields(normalized)
	if len(parts) < 3 {
		return map[string]any{"ok": false, "error": "usage: tail -N file"}, nil
	}
	n, _ := strconv.Atoi(parts[1])
	path := strings.Join(parts[2:], " ")
	abs, err := resolveWorkspacePath(rt, path)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if n <= 0 || n > len(lines) {
		n = len(lines)
	}
	tail := lines[len(lines)-n:]
	return map[string]any{"ok": true, "stdout": strings.Join(tail, "\n")}, nil
}

func readFileText(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(raw)
}

// scriptForPowerShell 给命令包一层外壳：固定输出编码为 UTF-8、出错即停、
// 并把原生命令（python / git 等）的退出码透传出去，否则失败也会变成 exit 0。
func scriptForPowerShell(cmd string) string {
	return "[Console]::OutputEncoding=[Text.Encoding]::UTF8; " +
		"$OutputEncoding=[Text.Encoding]::UTF8; " +
		"$ErrorActionPreference='Stop'; " +
		cmd + "; if ($LASTEXITCODE) { exit $LASTEXITCODE }"
}

// encodePowerShell 生成 -EncodedCommand 需要的 base64(UTF-16LE)。
// 用它而不是拼 -Command 字符串，是为了让命令里的引号原样保留，不被 Windows 参数转义破坏。
func encodePowerShell(script string) string {
	u := utf16.Encode([]rune(script))
	buf := make([]byte, 0, len(u)*2)
	for _, r := range u {
		buf = append(buf, byte(r), byte(r>>8))
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + fmt.Sprintf("\n…[truncated: kept %d of %d chars]", max, len(s))
}

func isUnix() bool {
	return os.PathSeparator == '/'
}

// BashTool 返回 bash 工具（包装 Run 函数以接入审批与事件）。
func BashTool(rt *state.Runtime) Tool {
	return Tool{
		Name:        "run_bash",
		Description: "Run a shell command in the workspace. On Windows this executes PowerShell (not cmd): ls/cat/grep/tail/head are auto-translated to Get-ChildItem/Get-Content/Select-String, but avoid sed and other Unix-only tools. Prefer the file_read and grep tools for inspecting files. Multi-line Python or code containing quotes must be written to a .py file and run as `python script.py`; inline `python -c \"...\"` often gets mangled. Long outputs are truncated and saved to files.",
		Properties: map[string]any{
			"command":           map[string]any{"type": "string", "description": "The command to run"},
			"timeout_seconds":   map[string]any{"type": "integer", "description": "Timeout in seconds"},
			"run_in_background": map[string]any{"type": "boolean", "description": "Start the process in the background and return immediately"},
		},
		Required: []string{"command"},
		Run: func(args map[string]any, rt *state.Runtime, w event.Writer) (map[string]any, error) {
			return runBash(args, rt, w)
		},
	}
}

func shortID() string {
	// 复用 state 的随机短 ID
	return state.NewShortID()
}
