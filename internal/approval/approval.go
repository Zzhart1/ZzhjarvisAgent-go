// Package approval 实现命令风险分类与人工审批（对应 Python 版 core/approval.py）。
package approval

import (
	"regexp"
	"sync"
)

// Request 是一次审批请求。
type Request struct {
	ID         string
	Command    string
	RiskReason string
	ToolName   string
}

// Decision 是审批结果。
type Decision struct {
	Approved bool
	Reason   string
}

// riskPattern 描述"命中即需要审批"的风险命令。
type riskPattern struct {
	Pattern *regexp.Regexp
	Reason  string
}

// dangerousPattern 描述"直接拦截"的危险命令。
// 黑名单，（?i)表示不区分大小写
var dangerousPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)rm\s+-rf`),
	regexp.MustCompile(`(?i)Remove-Item\s+.*-Recurse\s+.*-Force`),
	regexp.MustCompile(`(?i)del\s+/[fsq]`),
	regexp.MustCompile(`(?i)\bformat\b`),
	regexp.MustCompile(`(?i)\bshutdown\b`),
	regexp.MustCompile(`(?i)\bdiskpart\b`),
	regexp.MustCompile(`(?i)\bmkfs\b`),
	regexp.MustCompile(`(?i)\bdd\s+if=`),
	regexp.MustCompile(`(?i)--no-preserve-root`),
}

// 风险命令
var riskPatterns = []riskPattern{
	{regexp.MustCompile(`(?i)\bpip\s+install\b`), "Installs Python packages (network + system change)."},
	{regexp.MustCompile(`(?i)\buv\s+add\b`), "Installs Python packages (network + system change)."},
	{regexp.MustCompile(`(?i)\bnpm\s+install\b`), "Installs Node packages (network + system change)."},
	{regexp.MustCompile(`(?i)\bcargo\s+install\b`), "Installs Rust packages (network + system change)."},
	{regexp.MustCompile(`(?i)\bgo\s+get\b`), "Downloads Go modules (network + dependency change)."},
	{regexp.MustCompile(`(?i)\bcurl\b`), "Downloads content from the network."},
	{regexp.MustCompile(`(?i)\bwget\b`), "Downloads content from the network."},
	{regexp.MustCompile(`(?i)\bgit\s+clone\b`), "Clones a remote repository."},
	{regexp.MustCompile(`(?i)\bpython\s+-m\s+http\.server\b`), "Starts an HTTP server that does not exit."},
	{regexp.MustCompile(`(?i)\buvicorn\b`), "Starts a long-running dev server."},
	{regexp.MustCompile(`(?i)\bngrok\b`), "Creates a public tunnel to local services."},
	{regexp.MustCompile(`(?i)\bssh\b`), "Opens a remote shell / tunnel."},
}

var (
	riskOnce   sync.Once
	riskResult []riskPattern
)

// IsDangerous 判断命令是否命中危险黑名单（直接拦截，不允许审批）。
func IsDangerous(command string) bool {
	for _, p := range dangerousPatterns {
		if p.MatchString(command) {
			return true
		}
	}
	return false
}

// ClassifyRisk 返回命令命中风险规则时的原因；未命中返回空字符串。
func ClassifyRisk(command string) string {
	riskOnce.Do(func() { riskResult = riskPatterns }) //只执行一次赋值，并发安全
	for _, p := range riskResult {
		if p.Pattern.MatchString(command) {
			return p.Reason
		}
	}
	return ""
}
