package approval

import "testing"

func TestClassifyRisk(t *testing.T) {
	cases := []struct {
		command string
		want    bool
	}{
		{"pip install requests", true},
		{"python -m pip install numpy", true},
		{"npm install", true},
		{"uvicorn app:app --reload", true},
		{"curl https://example.com/x.zip", true},
		{"echo hello", false},
		{"python -c \"print(1+1)\"", false},
		{"dir", false},
	}
	for _, c := range cases {
		if got := ClassifyRisk(c.command) != ""; got != c.want {
			t.Errorf("ClassifyRisk(%q) risk=%v, want %v", c.command, got, c.want)
		}
	}
}

func TestIsDangerous(t *testing.T) {
	dangerous := []string{
		"rm -rf /",
		"Remove-Item -Recurse -Force C:\\",
		"format C:",
	}
	safe := []string{"rm file.txt", "Remove-Item file.txt", "echo hi"}
	for _, c := range dangerous {
		if !IsDangerous(c) {
			t.Errorf("IsDangerous(%q) = false, want true", c)
		}
	}
	for _, c := range safe {
		if IsDangerous(c) {
			t.Errorf("IsDangerous(%q) = true, want false", c)
		}
	}
}
