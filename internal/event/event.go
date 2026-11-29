// Package event 定义全链路统一的事件模型。
// 所有节点、工具、子 Agent 都通过 Writer 发事件；CLI/TUI/checkpoint/trace 都是它的消费者。
package event

// Event 是产出一个的结构化事件。
// Type 取值：workspace | graph_event | custom_event
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"event,omitempty"`
}

// Writer 是事件输出回调。每个"能发事件"的地方都接收一个 Writer。
type Writer func(Event)

// EmitCustom 发一个自定义事件（对应 Python 的 custom_event）。
func EmitCustom(w Writer, payload map[string]any) {
	if w == nil {
		return
	}
	//把事件交给w，w决定处处目的地，非常典型的事件驱动，回调模式
	w(Event{Type: "custom_event", Payload: payload})
}

// EmitGraph 发一个图节点更新事件（对应 Python 的 graph_event）。
// node 是节点名；fields 是该节点产生的关键字段摘要。
func EmitGraph(w Writer, node string, fields map[string]any) {
	if w == nil {
		return
	}
	w(Event{Type: "graph_event", Payload: map[string]any{node: fields}})
}

// EmitWorkspace 通知消费者本次运行的 workspace 路径。
func EmitWorkspace(w Writer, path string) {
	if w == nil {
		return
	}
	w(Event{Type: "workspace", Payload: map[string]any{"path": path}})
}
