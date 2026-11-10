package server

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/linguo2625469/workbuddy2api-panel/internal/auth"
	"github.com/linguo2625469/workbuddy2api-panel/internal/upstream"
)

// TestRefreshTransportErrorIsEgress：token 临近过期 + 网络断，refresh 的传输错误
// 只记出口、不喂账号熔断；末端回 upstream_network，而不是「没有可用账号」。
func TestRefreshTransportErrorIsEgress(t *testing.T) {
	up := &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("i/o timeout")}
		})},
		ChatHTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("i/o timeout")}
		})},
		ChatBaseCN: "https://fake.example",
	}
	p := testPoolWith(&auth.Auth{
		UID: "u1", AccessToken: "at1", RefreshToken: "rt1",
		ExpiresAt: time.Now().Add(time.Minute).Unix(),
	})
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 2})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "upstream_network" {
		t.Errorf("code=%q want upstream_network", body.Error.Code)
	}
	st, _ := p.Status("u1")
	if st.ErrTotal != 0 || st.BreakerFails != 0 || st.Cooling {
		t.Errorf("refresh 传输错误不得罚号：%+v", st)
	}
}
