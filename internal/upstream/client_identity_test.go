package upstream

import (
	"net/http"
	"testing"

	"github.com/linguo2625469/workbuddy2api-panel/internal/auth"
)

// TestClientIdentityRealmIsolation 5.11.3 的 X-Client-* 只发给国内版：
// 国际包停在 5.9.4，没有这层注入机制，套用等于加官方不存在的指纹。
func TestClientIdentityRealmIsolation(t *testing.T) {
	c := &Client{}
	cn := &auth.Auth{UID: "u-cn", AccessToken: "AT", Domain: "www.workbuddy.cn"}
	gl := &auth.Auth{UID: "u-gl", AccessToken: "AT", Domain: "www.workbuddy.ai"}

	reqCN := mustReq(t)
	c.CommonHeaders(reqCN, cn)
	for _, h := range []string{"X-Client-Version", "X-Client-Platform", "X-Client-Product"} {
		if reqCN.Header.Get(h) == "" {
			t.Errorf("CN 缺 %s", h)
		}
	}
	if got := reqCN.Header.Get("X-Client-Version"); got != defaultClientVersionCN {
		t.Errorf("CN X-Client-Version=%q want %q", got, defaultClientVersionCN)
	}

	reqGL := mustReq(t)
	c.CommonHeaders(reqGL, gl)
	for _, h := range []string{"X-Client-Version", "X-Client-Platform", "X-Client-Product"} {
		if v := reqGL.Header.Get(h); v != "" {
			t.Errorf("global 不应带 %s（实际 %q）", h, v)
		}
	}
}

// TestClientVersionRealmSplit UA 版本按 realm 分开，不会拼出官方不存在的组合。
func TestClientVersionRealmSplit(t *testing.T) {
	c := &Client{}
	cn := &auth.Auth{UID: "u-cn", Domain: "www.workbuddy.cn"}
	gl := &auth.Auth{UID: "u-gl", Domain: "www.workbuddy.ai"}
	if got := c.userAgent(cn); got != "WorkBuddy/5.11.3 WorkBuddy/5.11.3 CLI/2.176.0" {
		t.Errorf("CN UA=%q", got)
	}
	if got := c.userAgent(gl); got != "WorkBuddy/5.11.7 workbuddy-ai/5.11.7 CLI/2.176.0" {
		t.Errorf("GL UA=%q", got)
	}
}

func mustReq(t *testing.T) *http.Request {
	t.Helper()
	req, err := http.NewRequest("POST", "https://example.invalid/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}
