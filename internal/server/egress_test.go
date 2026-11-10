// egress_test.go 传输层失败的出口级归因：不罚账号、秒级阶梯、断链快速失败。
package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linguo2625469/workbuddy2api-panel/internal/auth"
	"github.com/linguo2625469/workbuddy2api-panel/internal/upstream"
)

// TestEgressBackoffLadder 秒级阶梯：1s→2s→4s→8s→15s 封顶；base=0 恒 0。
func TestEgressBackoffLadder(t *testing.T) {
	base := time.Second
	cases := []struct {
		streak int
		want   time.Duration
	}{
		{1, time.Second},
		{2, 2 * time.Second},
		{3, 4 * time.Second},
		{4, 8 * time.Second},
		{5, 15 * time.Second},
		{9, 15 * time.Second},
	}
	for _, c := range cases {
		got := egressBackoff(c.streak, base)
		// ±25% 抖动：落在 [0.75×, 1.25×]。
		lo := time.Duration(float64(c.want) * 0.75)
		hi := time.Duration(float64(c.want) * 1.25)
		if got < lo || got > hi {
			t.Errorf("streak=%d got=%s want in [%s,%s]", c.streak, got, lo, hi)
		}
	}
	if got := egressBackoff(3, 0); got != 0 {
		t.Errorf("base=0 got=%s want 0", got)
	}
}

// transportFailUpstream 所有出站请求返回非超时的传输层错误（连接重置）。
func transportFailUpstream() (*upstream.Client, *int64) {
	var calls int64
	rt := roundTripFunc(func(*http.Request) (*http.Response, error) {
		atomic.AddInt64(&calls, 1)
		return nil, errors.New("connection reset by peer")
	})
	return &upstream.Client{
		HTTP:          &http.Client{Transport: rt},
		ChatHTTP:      &http.Client{Transport: rt},
		ChatBaseCN:    "https://fake.example",
		BillingBaseCN: "https://fake.example",
	}, &calls
}

// TestEgressFailureDoesNotPenalizeAccounts 一次链路抖动轮转 3 个号：三个号都不得
// 记连败/降权，失败记在出口上（streak = 上游调用数）。
func TestEgressFailureDoesNotPenalizeAccounts(t *testing.T) {
	old := egressBackoffBase
	egressBackoffBase = 0
	defer func() { egressBackoffBase = old }()

	p := testPoolWith(
		&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "u2", AccessToken: "at2", ExpiresAt: 9999999999},
		&auth.Auth{UID: "u3", AccessToken: "at3", ExpiresAt: 9999999999},
	)
	up, calls := transportFailUpstream()
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`)))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if n := atomic.LoadInt64(calls); n != 3 {
		t.Fatalf("上游调用=%d want 3（MaxRotate=3，每次换号）", n)
	}
	for _, uid := range []string{"u1", "u2", "u3"} {
		st, ok := p.Status(uid)
		if !ok {
			t.Fatalf("缺账号 %s", uid)
		}
		if st.ConsecutiveFails != 0 {
			t.Errorf("%s 被记连败=%d（传输层失败不得记账号）", uid, st.ConsecutiveFails)
		}
		if !st.DegradeUntil.IsZero() {
			t.Errorf("%s 被降权到 %s（不应罚账号）", uid, st.DegradeUntil)
		}
	}
	if got := p.EgressStreak("direct:cn", time.Now()); got != 3 {
		t.Errorf("出口 streak=%d want 3（按出口记账）", got)
	}
}

// TestEgressGiveUpStopsRotation 出口已连续失败到阈值：下一请求只打 1 次，
// 返回 503 + upstream_network，不再把同样的失败重复 3 遍。
func TestEgressGiveUpStopsRotation(t *testing.T) {
	old := egressBackoffBase
	egressBackoffBase = 0
	defer func() { egressBackoffBase = old }()

	p := testPoolWith(
		&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "u2", AccessToken: "at2", ExpiresAt: 9999999999},
		&auth.Auth{UID: "u3", AccessToken: "at3", ExpiresAt: 9999999999},
	)
	now := time.Now()
	for i := 0; i < egressGiveUpStreak; i++ {
		p.NoteEgressFailure("direct:cn", now)
	}
	up, calls := transportFailUpstream()
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`)))

	if n := atomic.LoadInt64(calls); n != 1 {
		t.Fatalf("上游调用=%d want 1（断链后不再换号重试）", n)
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code=%d", rec.Code)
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
		t.Fatalf("非 JSON：%v (%s)", err, rec.Body.String())
	}
	if body.Error.Code != "upstream_network" {
		t.Errorf("code=%q want upstream_network", body.Error.Code)
	}
	if !strings.Contains(body.Error.GatewayHint, "network_egress") {
		t.Errorf("hint=%q want network_egress", body.Error.GatewayHint)
	}
}
