package pool

import (
	"testing"
	"time"
)

// TestEgressStreakWindow 连续失败累计；超过窗口自动视为新一轮；空键不记账。
func TestEgressStreakWindow(t *testing.T) {
	p := New("")
	base := time.Now()
	if got := p.NoteEgressFailure("direct:cn", base); got != 1 {
		t.Fatalf("first=%d want 1", got)
	}
	if got := p.NoteEgressFailure("direct:cn", base.Add(10*time.Second)); got != 2 {
		t.Fatalf("second=%d want 2", got)
	}
	if got := p.EgressStreak("direct:cn", base.Add(20*time.Second)); got != 2 {
		t.Fatalf("streak=%d want 2", got)
	}
	// 窗口外：重新从 1 开始。
	if got := p.NoteEgressFailure("direct:cn", base.Add(10*time.Second+egressWindow+time.Second)); got != 1 {
		t.Fatalf("after window=%d want 1", got)
	}
	// 过期未再失败：报 0。
	if got := p.EgressStreak("direct:cn", base.Add(10*time.Second+2*egressWindow+2*time.Second)); got != 0 {
		t.Fatalf("stale streak=%d want 0", got)
	}
	// 空键：忽略且返回 0，不写表。
	if got := p.NoteEgressFailure("", base); got != 0 {
		t.Fatalf("empty key=%d want 0", got)
	}
	if len(p.egress) != 1 {
		t.Fatalf("egress keys=%d want 1（空键不得写入）", len(p.egress))
	}
}

// TestEgressRealmsIndependent cn/global 两个出口互不影响。
func TestEgressRealmsIndependent(t *testing.T) {
	p := New("")
	now := time.Now()
	p.NoteEgressFailure("direct:cn", now)
	p.NoteEgressFailure("direct:cn", now)
	if got := p.EgressStreak("direct:cn", now); got != 2 {
		t.Fatalf("cn=%d want 2", got)
	}
	if got := p.EgressStreak("direct:global", now); got != 0 {
		t.Fatalf("global=%d want 0（不得串域）", got)
	}
	p.NoteEgressFailure("direct:global", now)
	if got := p.EgressStreak("direct:global", now); got != 1 {
		t.Fatalf("global=%d want 1", got)
	}
}

// TestEgressKeyCap 键表有上限：超限后清空重来，不无限增长。
func TestEgressKeyCap(t *testing.T) {
	p := New("")
	now := time.Now()
	for i := 0; i < maxEgressKeys+5; i++ {
		p.NoteEgressFailure("k"+time.Duration(i).String(), now)
	}
	if len(p.egress) > maxEgressKeys {
		t.Fatalf("egress keys=%d want <= %d", len(p.egress), maxEgressKeys)
	}
}
