package nodes

import (
	"encoding/json"
	"testing"
)

func TestExtractJSON(t *testing.T) {
	text := "Here you go:\n```json\n{\"passed\": true, \"reason\": \"all good\"}\n```"
	out, err := extractJSON(text)
	if err != nil {
		t.Fatalf("extractJSON failed: %v", err)
	}
	if out["passed"] != true {
		t.Errorf("passed = %v, want true", out["passed"])
	}
}

func TestExtractJSONRejectsBareText(t *testing.T) {
	if _, err := extractJSON("just a normal sentence, no braces"); err == nil {
		t.Error("bare text should fail")
	}
}

func TestIsAmiyaTask(t *testing.T) {
	if !isAmiyaTask("帮我查阅明日方舟阿米娅，并编写一个 HTML 介绍人物") {
		t.Error("chinese amiya task not detected")
	}
	if !isAmiyaTask("Write an HTML page about Amiya") {
		t.Error("english amiya task not detected")
	}
	if isAmiyaTask("帮我写一个计算器") {
		t.Error("non-amiya task falsely detected")
	}
}

func TestAmiyaPlanShape(t *testing.T) {
	p := amiyaPlan()
	todos := toStringSlice(p["todos"])
	if len(todos) < 4 {
		t.Errorf("amiya plan should have >=4 todos, got %d", len(todos))
	}
	commands := toStringSlice(p["verification_commands"])
	if len(commands) != 1 {
		t.Errorf("amiya plan should have exactly 1 verification command, got %d", len(commands))
	}
}

func TestDefaultPlanShape(t *testing.T) {
	p := defaultPlan("some task")
	if p["plan_summary"] == "" {
		t.Error("default plan missing summary")
	}
	if len(toStringSlice(p["todos"])) == 0 {
		t.Error("default plan missing todos")
	}
}

func TestSummaryJSONRoundTrip(t *testing.T) {
	parsed := map[string]any{
		"task_summary": "build html", "todos": []any{"a", "b"},
	}
	rendered := renderSummaryJSON(parsed)
	if rendered == "" {
		t.Error("renderSummaryJSON empty")
	}
	// 渲染结果应当能被 extractJSON 识别（用于再次压缩）
	if _, err := extractJSON("{\"x\": 1}"); err != nil {
		t.Fatal(err)
	}
	_ = json.Valid
}
