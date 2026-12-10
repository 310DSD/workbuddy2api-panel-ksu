package upstream

import (
	"strings"
	"testing"
)

// TestRe2Pattern JS 的 \u 转义（RE2 不认）必须译成 \x{...}；译后仍编不过则丢弃。
func TestRe2Pattern(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{`^[^\uD800-\uDFFF]*$`, `^[^\x{D800}-\x{DFFF}]*$`, true},
		{`a\u0041b`, `a\x{0041}b`, true},
		{`plain`, `plain`, true},
		{`\\uD800[`, ``, false}, // 译后仍编不过 → 丢弃
	}
	for _, c := range cases {
		got, ok := re2Pattern(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("re2Pattern(%q)=(%q,%v) want (%q,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

// TestPrepareBodyFixesUnicodePattern 出站 schema 里的 \u 转义被译成 RE2 可编形式。
func TestPrepareBodyFixesUnicodePattern(t *testing.T) {
	body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object","properties":{"path":{"type":"string","pattern":"^[^\\uD800-\\uDFFF]*$"}}}}}]}`)
	out := PrepareBodyOpt(body, false)
	if !strings.Contains(string(out), `\x{D800}`) {
		t.Fatalf("出站 schema 未译 \\u 转义：%s", out)
	}
	if strings.Contains(string(out), `\uD800`) {
		t.Fatalf("出站 schema 仍残留 \\u：%s", out)
	}
}
