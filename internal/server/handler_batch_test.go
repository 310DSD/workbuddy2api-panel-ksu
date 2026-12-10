package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/linguo2625469/workbuddy2api-panel/internal/auth"
	"github.com/linguo2625469/workbuddy2api-panel/internal/session"
	"github.com/linguo2625469/workbuddy2api-panel/internal/upstream"
)

// errReader 读一次后返回错误（模拟上游中途断流）。
type errReader struct{ sent bool }

func (r *errReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"半句\"}}]}\n\n"), nil
	}
	return 0, errors.New("unexpected EOF")
}
func (r *errReader) Close() error { return nil }

// TestNonJSONBodyRejectedLocally 畸形体不再转发给上游（省一次真扣积分），
// 400 里带出开头片段。
func TestNonJSONBodyRejectedLocally(t *testing.T) {
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) { calls++; return 200, sseOK, true })
	p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader("POST /v2/chat HTTP/1.1\r\n\r\n")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code=%d want 400 body=%s", rec.Code, rec.Body.String())
	}
	if calls != 0 {
		t.Fatalf("畸形体不应打上游，calls=%d", calls)
	}
	if !strings.Contains(rec.Body.String(), "not valid JSON") {
		t.Errorf("body=%s", rec.Body.String())
	}
}

// TestEmptyModelFallsBackToAuto 省略 model 时回落上游 auto 路由。
func TestEmptyModelFallsBackToAuto(t *testing.T) {
	var seen []byte
	up := &upstreamClientWithBody{capture: &seen}
	h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999}), Upstream: up.client()})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"messages":[{"role":"user","content":"hi"}]}`)))
	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(seen, &body); err != nil {
		t.Fatalf("上游 body 不是 JSON: %v", err)
	}
	if body["model"] != "auto" {
		t.Errorf("model=%v want auto", body["model"])
	}
}

// upstreamClientWithBody 捕获上游收到的 body。
type upstreamClientWithBody struct{ capture *[]byte }

func (u *upstreamClientWithBody) client() *upstream.Client {
	return &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			*u.capture = raw
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}},
				Body: io.NopCloser(strings.NewReader(sseOK))}, nil
		})},
		ChatBaseCN: "https://fake.example",
	}
}

// TestMidStreamBreakNotInterrupted 客户端还在、上游断流：记 502 stream_error，
// 不是「客户端中断」，也不罚账号。
func TestMidStreamBreakNotInterrupted(t *testing.T) {
	up := &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}},
				Body: &errReader{}}, nil
		})},
		ChatBaseCN: "https://fake.example",
	}
	p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"hi"}]}`)))
	if rec.Code != 200 {
		t.Fatalf("code=%d（流已开始，状态码仍是 200）body=%s", rec.Code, rec.Body.String())
	}
	st, _ := p.Status("u1")
	if st.Cooling || st.ErrTotal != 0 || st.BreakerFails != 0 {
		t.Errorf("上游断流不得罚号：%+v", st)
	}
}

// TestRequestLevelErrorKeepsSessionBinding 请求级错误（11151）不解绑会话粘性：
// 下一轮仍应落在同一个号上，前缀缓存不被作废。
func TestRequestLevelErrorKeepsSessionBinding(t *testing.T) {
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		return 400, `{"code":11151,"msg":"a message has empty content"}`, false
	})
	p := testPoolWith(
		&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "u2", AccessToken: "at2", ExpiresAt: 9999999999},
	)
	st := newBindStore()
	sess := session.New(session.Config{TTL: time.Minute, Store: st,
		Available: func() []string { return []string{"u1", "u2"} }})
	h := NewHandler(Config{Pool: p, Upstream: up, Session: sess})
	body := `{"model":"glm-5.2","messages":[{"role":"user","content":""}],"metadata":{"conversation_id":"conv-x"}}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code=%d", rec.Code)
	}
	st.mu.Lock()
	bound := st.binds["conv-x"]
	st.mu.Unlock()
	if bound == "" {
		t.Fatal("请求级错误不应解绑会话粘性（binds 为空）")
	}
}
