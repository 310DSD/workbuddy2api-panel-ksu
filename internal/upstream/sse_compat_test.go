package upstream

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestTruncationNotAfterErrorFrame error 帧本身就是终态：随后 EOF 不得再补
// finish_reason=length（客户端按最后一个终态判结果，「截断」会盖掉「失败」）。
func TestTruncationNotAfterErrorFrame(t *testing.T) {
	stream := "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"半句\"}}]}\n\n" +
		"data: {\"error\":{\"message\":\"boom\",\"code\":6004}}\n\n"
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(stream), nil); err != nil {
		t.Fatalf("StreamHint err=%v", err)
	}
	if n, last := finishCount(sseFrames(rec.Body.String())); n != 0 {
		t.Fatalf("error 帧后不得补终态：finish 帧数=%d last=%q body=%q", n, last, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "boom") {
		t.Fatal("error 帧必须透传")
	}
}

// TestNormalizeFrameUsageOnlyGetsEmptyChoice 纯 usage 帧的 "choices":[] 会让严格
// 客户端整轮报 "no choices in chunk"；规范化为一个空 delta 的 choice。
func TestNormalizeFrameUsageOnlyGetsEmptyChoice(t *testing.T) {
	out := normalizeFrame(map[string]any{
		"id":      "c1",
		"choices": []any{},
		"usage":   map[string]any{"prompt_tokens": float64(3), "completion_tokens": float64(1)},
	})
	chs, ok := out["choices"].([]any)
	if !ok || len(chs) != 1 {
		t.Fatalf("choices=%v want 1 个空 choice", out["choices"])
	}
	c := chs[0].(map[string]any)
	if _, has := c["finish_reason"]; has {
		t.Fatalf("空 choice 不得带 finish_reason：%v", c)
	}
	d, _ := c["delta"].(map[string]any)
	if _, has := d["content"]; has {
		t.Fatalf("空 choice 的 delta 应为空：%v", d)
	}
	// usage 原样保留。
	if _, ok := out["usage"].(map[string]any); !ok {
		t.Fatalf("usage 丢失：%v", out["usage"])
	}
}

// TestNormalizeFrameKeepsContentChoices 正常帧不受空 choice 补丁影响。
func TestNormalizeFrameKeepsContentChoices(t *testing.T) {
	out := normalizeFrame(map[string]any{
		"choices": []any{map[string]any{"index": float64(0), "delta": map[string]any{"content": "hi"}}},
	})
	chs, _ := out["choices"].([]any)
	if len(chs) != 1 {
		t.Fatalf("choices=%d want 1", len(chs))
	}
	d := chs[0].(map[string]any)["delta"].(map[string]any)
	if d["content"] != "hi" {
		t.Fatalf("content=%v", d["content"])
	}
}

var _ = json.Valid
