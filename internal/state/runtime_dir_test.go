package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeDirFreshWorkspace(t *testing.T) {
	ws := t.TempDir()
	got := RuntimeDir(ws, "checkpoints")
	want := filepath.Join(ws, RuntimeDirName, "checkpoints")
	if got != want {
		t.Fatalf("新 workspace 应直接走新目录: got %q want %q", got, want)
	}
}

func TestRuntimeDirMigratesLegacyDir(t *testing.T) {
	ws := t.TempDir()
	legacy := filepath.Join(ws, LegacyRuntimeDirName, "checkpoints")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	cp := filepath.Join(legacy, "checkpoint.json")
	if err := os.WriteFile(cp, []byte(`{"status":"running"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	got := RuntimeDir(ws, "checkpoints")
	want := filepath.Join(ws, RuntimeDirName, "checkpoints")
	if got != want {
		t.Fatalf("应迁移到新目录: got %q want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(got, "checkpoint.json")); err != nil {
		t.Fatalf("迁移后旧断点文件丢失: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ws, LegacyRuntimeDirName)); !os.IsNotExist(err) {
		t.Fatalf("旧目录应已被整体迁走, stat err=%v", err)
	}
}

func TestRuntimeDirKeepsLegacyWhenNewExists(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, LegacyRuntimeDirName), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, RuntimeDirName), 0o755); err != nil {
		t.Fatal(err)
	}

	got := RuntimeDir(ws)
	if got != filepath.Join(ws, RuntimeDirName) {
		t.Fatalf("新旧并存时应使用新目录: got %q", got)
	}
	if _, err := os.Stat(filepath.Join(ws, LegacyRuntimeDirName)); err != nil {
		t.Fatalf("新旧并存时不应删除旧目录: %v", err)
	}
}
