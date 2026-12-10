package upstream

import "testing"

// TestIsAccountRestriction 11140 两种账号限制形态都要求 code 11140；
// 泛化「已被限制」不能再匹配（模型级限制会误停整个域）。
func TestIsAccountRestriction(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"中文账号限制", `{"code":11140,"msg":"账号存在异常行为，已被限制使用"}`, true},
		{"英文 unusual activity", `{"error":{"code":11140,"message":"unusual activity detected"}}`, true},
		{"request illegal + 11140", `{"code":11140,"msg":"request illegal"}`, true},
		{"request illegal 无 code", `{"code":11-128,"msg":"request illegal"}`, false},
		{"模型级已被限制", `{"code":11140,"msg":"该模型已被限制使用"}`, false},
		{"无 code 的中文文书", `{"msg":"账号存在异常行为，已被限制使用"}`, false},
		{"模型限流", `{"code":11140,"msg":"The model provider is rate-limiting requests."}`, false},
	}
	for _, c := range cases {
		if got := IsAccountRestriction(c.body); got != c.want {
			t.Errorf("%s: IsAccountRestriction=%v want %v", c.name, got, c.want)
		}
	}
}
