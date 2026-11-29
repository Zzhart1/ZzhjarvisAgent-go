package provider

import "testing"

func TestHasVersionPath(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://api.deepseek.com", false},
		{"https://api.deepseek.com/v1", true},
		{"https://ark.cn-beijing.volces.com/api/v3", true},
		{"https://ark.cn-beijing.volces.com/api/coding/v3", true},
		{"http://127.0.0.1:11434", false},
		{"https://open.bigmodel.cn/api/paas/v4", true},
		{"https://example.com/api/vendor", false},
	}
	for _, c := range cases {
		if got := hasVersionPath(c.url); got != c.want {
			t.Errorf("hasVersionPath(%q) = %v, want %v", c.url, got, c.want)
		}
	}
}
