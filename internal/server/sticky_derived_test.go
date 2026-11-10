package server

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/linguo2625469/workbuddy2api-panel/internal/auth"
	"github.com/linguo2625469/workbuddy2api-panel/internal/session"
)

// TestStickyDerivedKeyForUserIDOnly 只发 metadata.user_id 的客户端也必须粘账号：
// 内容派生键是对话级的，不会把一个 user 的全部对话钉同一号。
func TestStickyDerivedKeyForUserIDOnly(t *testing.T) {
	var served []string
	up := newFakeUpstream(t, func(authz string) (int, string, bool) {
		served = append(served, authz)
		return 200, sseOK, true
	})
	p := testPoolWith(
		&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "u2", AccessToken: "at2", ExpiresAt: 9999999999},
	)
	st := newBindStore()
	sess := session.New(session.Config{
		TTL:       time.Minute,
		Store:     st,
		Available: func() []string { return []string{"u1", "u2"} },
	})
	h := NewHandler(Config{Pool: p, Upstream: up, Session: sess})

	body := `{"model":"glm-5.2","messages":[{"role":"user","content":"hello"}],"metadata":{"user_id":"user-1"}}`
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("第 %d 次 code=%d body=%s", i+1, rec.Code, rec.Body.String())
		}
	}
	if len(served) != 2 || served[0] != served[1] {
		t.Fatalf("两轮应粘同一账号，实际 %v（只发 user_id 时旧实现每轮轮换）", served)
	}
	key := session.DeriveCacheKey([]byte(body))
	if key == "" {
		t.Fatal("DeriveCacheKey 不应为空")
	}
	st.mu.Lock()
	bound := st.binds[key]
	st.mu.Unlock()
	if bound == "" {
		t.Fatalf("应按派生键绑定账号；binds=%v", st.binds)
	}
}
