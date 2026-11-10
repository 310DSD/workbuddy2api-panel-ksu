package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/linguo2625469/workbuddy2api-panel/internal/auth"
)

// TestEmptyContentFailFast 11151：请求级错误，只打一次上游、不罚号、400 透传。
func TestEmptyContentFailFast(t *testing.T) {
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		return 400, `{"code":11151,"msg":"a message has empty content"}`, false
	})
	p := testPoolWith(
		&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "u2", AccessToken: "at2", ExpiresAt: 9999999999},
	)
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":""}]}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code=%d want 400 body=%s", rec.Code, rec.Body.String())
	}
	if calls != 1 {
		t.Fatalf("上游调用=%d want 1（请求级错误不得轮转）", calls)
	}
	if !strings.Contains(rec.Body.String(), "empty_content") {
		t.Fatalf("body=%s 应含 empty_content", rec.Body.String())
	}
	st, _ := p.Status("u1")
	if st.Cooling || st.ConsecutiveFails != 0 || st.ErrTotal != 0 {
		t.Errorf("账号被罚：%+v", st)
	}
}
