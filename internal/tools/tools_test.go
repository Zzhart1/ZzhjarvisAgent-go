package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zzhjarvis/internal/state"
)

func testRuntime(t *testing.T) *state.Runtime {
	t.Helper()
	ws := t.TempDir()
	return &state.Runtime{
		Workspace:          ws,
		ReadFiles:          map[string]state.FileSnapshot{},
		ApprovalMode:       "auto",
		BashDefaultTimeout: 30,
		BashMaxTimeout:     60,
		BashMaxOutputChars: 6000,
	}
}

func TestResolveWorkspacePathInsideAndOutside(t *testing.T) {
	rt := testRuntime(t)
	inside, err := resolveWorkspacePath(rt, "workspace/hello.py")
	if err != nil {
		t.Fatalf("inside path should resolve: %v", err)
	}
	if !strings.HasSuffix(inside, "hello.py") {
		t.Errorf("resolved to %s", inside)
	}
	// 绝对路径逃逸尝试
	if _, err := resolveWorkspacePath(rt, "C:\\Windows\\System32\\evil.exe"); err == nil {
		t.Error("escape attempt should be rejected")
	}
	// ../ 逃逸
	if _, err := resolveWorkspacePath(rt, "../evil.py"); err == nil {
		t.Error("parent traversal should be rejected")
	}
}

func TestNormalizeCommand(t *testing.T) {
	cases := map[string]string{
		"python3 -c \"print(1)\"":      "python -c \"print(1)\"",
		"pip3 install x":               "pip install x",
		"ls":                           "Get-ChildItem",
		"cat hello.txt":                "Get-Content -LiteralPath 'hello.txt'",
		"pwd":                          "(Get-Location).Path",
		"tail -5 demo.txt":             "tail_native 5 demo.txt",
		"grep -i \"hello\" index.html": "Select-String -Path 'index.html' -Pattern 'hello'",
		"rm -f a.py b.py":              "Remove-Item -LiteralPath 'a.py','b.py' -Force -ErrorAction SilentlyContinue",
		"rm -rf .zzhjarvis/scratch":    "Remove-Item -LiteralPath '.zzhjarvis/scratch' -Recurse -Force -ErrorAction SilentlyContinue",
	}
	for in, want := range cases {
		got := normalizeCommand(in, "C:\\ws")
		if got != want {
			t.Errorf("normalizeCommand(%q) = %q, want %q", in, got, want)
		}
	}
	got := normalizeCommand("cd /workspace && pwd", "C:\\ws")
	if !strings.Contains(got, "C:\\ws") {
		t.Errorf("cd /workspace should resolve to workspace, got %q", got)
	}
}

func TestRunBashBasic(t *testing.T) {
	rt := testRuntime(t)
	res, err := runBash(map[string]any{"command": "echo hello-from-zzhjarvis"}, rt, nil)
	if err != nil {
		t.Fatalf("runBash error: %v", err)
	}
	if res["ok"] != true {
		t.Errorf("expected ok, got %v (stderr=%v)", res["ok"], res["stderr"])
	}
	if !strings.Contains(res["stdout"].(string), "hello-from-zzhjarvis") {
		t.Errorf("stdout missing marker: %v", res["stdout"])
	}
}

func TestRunBashRmDeletesFile(t *testing.T) {
	rt := testRuntime(t)
	abs := filepath.Join(rt.Workspace, "tmp_delete.txt")
	if err := os.WriteFile(abs, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, _ := runBash(map[string]any{"command": "rm -f tmp_delete.txt"}, rt, nil)
	if res["ok"] != true {
		t.Fatalf("rm -f should succeed: %v", res)
	}
	if _, err := os.Stat(abs); !os.IsNotExist(err) {
		t.Error("tmp_delete.txt should have been deleted")
	}
}

func TestRunBashDangerousBlocked(t *testing.T) {
	rt := testRuntime(t)
	res, _ := runBash(map[string]any{"command": "rm -rf /"}, rt, nil)
	if res["ok"] == true {
		t.Error("dangerous command must be blocked")
	}
}

func TestFileWriteRequiresRead(t *testing.T) {
	rt := testRuntime(t)
	// 新建文件：不需要先读
	res, _ := writeFile(map[string]any{"file_path": "workspace/new.txt", "content": "hello"}, rt, nil)
	if res["ok"] != true {
		t.Fatalf("new file write should succeed: %v", res)
	}
	// 再次写已存在文件：必须先读
	res, _ = writeFile(map[string]any{"file_path": "workspace/new.txt", "content": "overwrite"}, rt, nil)
	if res["ok"] == true {
		t.Error("overwriting unread existing file must fail")
	}
	// 先读后写：允许
	if _, err := readFile(map[string]any{"file_path": "workspace/new.txt"}, rt, nil); err != nil {
		t.Fatal(err)
	}
	res, _ = writeFile(map[string]any{"file_path": "workspace/new.txt", "content": "after-read"}, rt, nil)
	if res["ok"] != true {
		t.Errorf("write after read should succeed: %v", res)
	}
}

func TestTodoWritePersists(t *testing.T) {
	rt := testRuntime(t)
	st := &state.GraphState{Runtime: rt}
	tool := TodoWriteTool(st)
	res, err := tool.Run(map[string]any{
		"todos":                 []any{"step one", "step two"},
		"acceptance_criteria":   []any{"done"},
		"verification_commands": []any{"echo ok"},
	}, rt, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res["ok"] != true || res["updated"].(int) != 2 {
		t.Fatalf("todo write result: %v", res)
	}
	raw, err := os.ReadFile(filepath.Join(rt.Workspace, "TODO.md"))
	if err != nil {
		t.Fatalf("TODO.md missing: %v", err)
	}
	if !strings.Contains(string(raw), "step one") {
		t.Error("TODO.md missing content")
	}
}

func TestNotepadAppendAndRead(t *testing.T) {
	rt := testRuntime(t)
	res, _ := notepadAppend(map[string]any{"title": "research", "content": "Amiya is a character"}, rt, nil)
	if res["ok"] != true {
		t.Fatal("append failed")
	}
	res, _ = notepadRead(map[string]any{}, rt, nil)
	if !strings.Contains(res["content"].(string), "Amiya") {
		t.Error("notepad read missing content")
	}
}
