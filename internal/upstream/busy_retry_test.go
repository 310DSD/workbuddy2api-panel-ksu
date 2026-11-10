package upstream

import (
	"testing"
	"time"
)

func TestParseBusyRetryAfter(t *testing.T) {
	cases := []struct {
		name string
		body string
		want time.Duration
		ok   bool
	}{
		{"6020 data.retry_after", `{"code":6020,"data":{"queue_position":3,"retry_after":12}}`, 12 * time.Second, true},
		{"11134 retry_policy.retry_after", `{"code":11134,"retry_policy":{"retry":true,"retry_after":8}}`, 8 * time.Second, true},
		{"cap 600s", `{"code":11134,"retry_policy":{"retry_after":99999}}`, 600 * time.Second, true},
		{"none", `{"code":11134,"msg":"no wait info"}`, 0, false},
		{"bad json", `not json`, 0, false},
	}
	for _, c := range cases {
		got, ok := parseBusyRetryAfter([]byte(c.body))
		if ok != c.ok || got != c.want {
			t.Errorf("%s: got=%s,%v want=%s,%v", c.name, got, ok, c.want, c.ok)
		}
	}
}
