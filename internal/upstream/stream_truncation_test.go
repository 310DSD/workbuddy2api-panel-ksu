// stream_truncation_test.go 上游断流补截断终态：半截回答不得伪装成正常收尾。
package upstream

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func sseFrames(body string) []map[string]any {
	var out []map[string]any
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &obj) == nil {
			out = append(out, obj)
		}
	}
	return out
}

func finishCount(frames []map[string]any) (total int, last string) {
	for _, obj := range frames {
		chs, _ := obj["choices"].([]any)
		for _, ci := range chs {
			c, _ := ci.(map[string]any)
			if fr, ok := c["finish_reason"].(string); ok && fr != "" {
				total++
				last = fr
			}
		}
	}
	return
}

// TestStreamInterruptedEmitsTruncationTerminal 上游说一半 EOF（无 finish_reason、
// 无 [DONE]）→ 必须补一帧 finish_reason=length，且恰好一帧。
func TestStreamInterruptedEmitsTruncationTerminal(t *testing.T) {
	stream := "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"半句\"}}]}\n\n"
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(stream), nil); err != nil {
		t.Fatalf("StreamHint err=%v", err)
	}
	frames := sseFrames(rec.Body.String())
	if n, last := finishCount(frames); n != 1 || last != TruncationFinishReason {
		t.Fatalf("finish 帧数=%d last=%q want 1/%q；body=%q", n, last, TruncationFinishReason, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "[DONE]") {
		t.Fatal("必须补 [DONE]")
	}
}

// TestStreamNormalDoneNoExtraTerminal 正常收尾（finish_reason=stop + [DONE]）不得
// 多补一帧 length。
func TestStreamNormalDoneNoExtraTerminal(t *testing.T) {
	stream := "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"完整\"}}]}\n\n" +
		"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: [DONE]\n\n"
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(stream), nil); err != nil {
		t.Fatalf("StreamHint err=%v", err)
	}
	if n, last := finishCount(sseFrames(rec.Body.String())); n != 1 || last != "stop" {
		t.Fatalf("finish 帧数=%d last=%q want 1/stop", n, last)
	}
}

// TestStreamInterruptedToolCallSingleTerminal 原生 tool_calls 流断流：补且只补一帧
// 截断终态（原生调用不走 synth 路径，toolFinishSent=false；关键是不得补两帧）。
func TestStreamInterruptedToolFinishNoDoubleTerminal(t *testing.T) {
	stream := "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"type\":\"function\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{}\"}}]}}]}\n\n"
	repair := NewMarkupRepair(map[string]bool{"read_file": true}, false)
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(stream), nil, WithMarkupRepair(repair)); err != nil {
		t.Fatalf("StreamHint err=%v", err)
	}
	if n, last := finishCount(sseFrames(rec.Body.String())); n != 1 || last != TruncationFinishReason {
		t.Fatalf("finish 帧数=%d last=%q want 1/%q", n, last, TruncationFinishReason)
	}
}

// TestStreamMarkupSynthToolCallSingleTerminal 上游从正文还原出工具调用、但流在
// [DONE]/finish 前断掉：只能有一个 finish=length 终态，不能再补 tool_calls 后再补
// 一个 length（两个 finish_reason 会互相覆盖，客户端读到哪个都不对）。
func TestStreamMarkupSynthToolCallSingleTerminal(t *testing.T) {
	block := mkBlock(mkInvoke("read_file", mkParam("path", "/a")))
	payload, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{
			"index": 0,
			"delta": map[string]any{"content": block},
		}},
	})
	stream := "data: " + string(payload) + "\n\n"
	repair := NewMarkupRepair(map[string]bool{"read_file": true}, false)
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(stream), nil, WithMarkupRepair(repair)); err != nil {
		t.Fatalf("StreamHint err=%v", err)
	}
	if n, last := finishCount(sseFrames(rec.Body.String())); n != 1 || last != "tool_calls" {
		t.Fatalf("finish 帧数=%d last=%q want 1/tool_calls（合成调用已有终态，不得再补 length）", n, last)
	}
}
