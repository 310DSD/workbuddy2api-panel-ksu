// payload_system_test.go 兜底 system 只声明行为、不声明身份（issue #187）。
package upstream

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEnsureConsoleSystemBehaviorOnly(t *testing.T) {
	in := `{"model":"m","messages":[{"role":"user","content":"hi"}]}`
	out := ensureConsoleSystem([]byte(in))
	var obj struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatalf("输出不是 JSON：%v (%s)", err, out)
	}
	if len(obj.Messages) != 2 || obj.Messages[0].Role != "system" {
		t.Fatalf("应前置一条 system：%s", out)
	}
	if obj.Messages[0].Content != consoleSystemFallback {
		t.Errorf("兜底 system=%q want %q", obj.Messages[0].Content, consoleSystemFallback)
	}
	if strings.Contains(strings.ToLower(obj.Messages[0].Content), "you are") {
		t.Error("兜底 system 不得声明身份（issue #187）")
	}
}

func TestEnsureConsoleSystemLeavesSystemAlone(t *testing.T) {
	in := `{"model":"m","messages":[{"role":"system","content":"you are a pirate"},{"role":"user","content":"hi"}]}`
	out := ensureConsoleSystem([]byte(in))
	if string(out) != in {
		t.Errorf("首条已是 system 时不得改动：\n in=%s\nout=%s", in, out)
	}
}
