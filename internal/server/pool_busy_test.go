package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/linguo2625469/workbuddy2api-panel/internal/auth"
)

// TestPoolBusyWhenAllInFlight 全池在途占满：回 429 pool_busy + Retry-After，
// 不是 503「账号不可用」（后者会被标准客户端当服务故障重试，把槽位压得更满）。
func TestPoolBusyWhenAllInFlight(t *testing.T) {
	p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at", ExpiresAt: 9999999999})
	p.SetMaxInFlight(1)
	if !p.Acquire("u1") {
		t.Fatal("acquire")
	}
	defer p.Release("u1")

	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) { calls++; return 200, sseOK, true })
	h := NewHandler(Config{Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`)))

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("code=%d want 429 body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Retry-After"); got != "5" {
		t.Errorf("Retry-After=%q want 5", got)
	}
	var body struct {
		Error struct {
			Code        string `json:"code"`
			GatewayHint string `json:"gateway_hint"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "pool_busy" {
		t.Errorf("code=%q want pool_busy", body.Error.Code)
	}
	if calls != 0 {
		t.Errorf("在途占满不该打上游，calls=%d", calls)
	}
}
