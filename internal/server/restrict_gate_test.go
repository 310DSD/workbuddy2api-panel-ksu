package server

import (
	"testing"
	"time"
)

// TestRestrictionThresholdScales 阈值随池子规模缩放（每 10 个可用号 +1，下限 2）：
// 大池子上 0.6% 的账号出事不该让 100% 请求失败。
func TestRestrictionThresholdScales(t *testing.T) {
	cases := []struct{ healthy, want int }{
		{0, 2}, {1, 2}, {19, 2}, {20, 2}, {29, 2}, {30, 3}, {340, 34},
	}
	for _, c := range cases {
		if got := restrictionThreshold(c.healthy); got != c.want {
			t.Errorf("healthy=%d threshold=%d want %d", c.healthy, got, c.want)
		}
	}
}

// TestRestrictionGatePerRealm 连坐暂停按域隔离：CN 的扫荡不能停掉 global。
func TestRestrictionGatePerRealm(t *testing.T) {
	var g restrictionGate
	hold := time.Minute
	if g.note("cn", "a", hold, 0) {
		t.Fatal("1 个号不该暂停")
	}
	if !g.note("cn", "b", hold, 0) {
		t.Fatal("CN 第 2 个号应触发 CN 暂停")
	}
	if d := g.remaining("cn"); d <= 0 {
		t.Fatal("CN 应处于暂停")
	}
	if d := g.remaining("global"); d != 0 {
		t.Fatalf("global remaining=%v want 0（按域隔离）", d)
	}
}

// TestRestrictionGateExponentialBackoff 连续触发按 2 倍退避，封顶 restrictionHoldMax。
func TestRestrictionGateExponentialBackoff(t *testing.T) {
	var g restrictionGate
	hold := time.Hour
	// 第一轮
	g.note("cn", "a", hold, 0)
	if !g.note("cn", "b", hold, 0) {
		t.Fatal("第 1 轮应触发")
	}
	d1 := g.remaining("cn")
	// 第二轮（暂停期内再凑两个号）
	g.note("cn", "c", hold, 0)
	if !g.note("cn", "d", hold, 0) {
		t.Fatal("第 2 轮应触发")
	}
	d2 := g.remaining("cn")
	if d2 <= d1 {
		t.Fatalf("第二轮暂停 %v 应大于第一轮 %v（指数退避）", d2, d1)
	}
	if d2 > restrictionHoldMax+time.Second {
		t.Fatalf("第二轮暂停 %v 超上限 %v", d2, restrictionHoldMax)
	}
}

// TestRestrictionGateRelease 一键解除清掉各域暂停与 streak，并回显剩余时长。
func TestRestrictionGateRelease(t *testing.T) {
	var g restrictionGate
	g.note("cn", "a", time.Minute, 0)
	g.note("cn", "b", time.Minute, 0)
	g.note("global", "x", time.Minute, 0)
	g.note("global", "y", time.Minute, 0)
	rel := g.release()
	if rel["cn"] == "" || rel["global"] == "" {
		t.Fatalf("release=%v 应回显两个域", rel)
	}
	if g.remaining("cn") != 0 || g.remaining("global") != 0 {
		t.Fatal("release 后不应再有暂停")
	}
	if rel := g.release(); len(rel) != 0 {
		t.Fatalf("再次 release 应为空，实际 %v", rel)
	}
}
