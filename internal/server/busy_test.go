// busy_test.go 11134/6021 通道级容量：不罚号、不轮转、429 + Retry-After。
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/linguo2625469/workbuddy2api-panel/internal/auth"
)

func TestProviderBusyNoRotateNoPenalty(t *testing.T) {
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		return 500, `{"code":11134,"msg":"the model provider is temporarily unavailable, please retry later","retry_policy":{"retry":true,"retry_after":8}}`, false
	})
	p := testPoolWith(
		&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "u2", AccessToken: "at2", ExpiresAt: 9999999999},
	)
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`)))

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("code=%d want 429 body=%s", rec.Code, rec.Body.String())
	}
	if calls != 1 {
		t.Fatalf("上游调用=%d want 1（通道级忙不得换号重试）", calls)
	}
	if got := rec.Header().Get("Retry-After"); got != "8" {
		t.Fatalf("Retry-After=%q want 8（上游 retry_policy）", got)
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("非 JSON：%v (%s)", err, rec.Body.String())
	}
	if body.Error.Code != "upstream_busy" {
		t.Errorf("code=%q want upstream_busy", body.Error.Code)
	}
	for _, uid := range []string{"u1", "u2"} {
		st, _ := p.Status(uid)
		if st.Cooling || st.ErrTotal != 0 || st.BreakerFails != 0 {
			t.Errorf("%s 被罚：%+v（通道级忙不得罚号）", uid, st)
		}
	}
}
