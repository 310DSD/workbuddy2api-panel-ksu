package upstream

import "testing"

// TestClassifyToolSchemaRejected 11129/11152 是请求级错误（tools 定义问题），
// 必须归 ErrBadParams：不罚号、不轮转、400 透传。
func TestClassifyToolSchemaRejected(t *testing.T) {
	cases := []string{
		`{"code":11129,"msg":"invalid function call parameters"}`,
		`{"error":{"code":11152,"message":"工具名称不规范"}}`,
	}
	for _, body := range cases {
		if got := Classify(400, body); got != ErrBadParams {
			t.Errorf("Classify(400,%s)=%v want ErrBadParams", body, got)
		}
	}
}
