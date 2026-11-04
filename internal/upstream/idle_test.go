package upstream

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestMonitorBodyIdleCutoff 静默超过 idle（配小值）→ Read 返回错误（context canceled）。
func TestMonitorBodyIdleCutoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// 模拟真实 resp.Body：阻塞直到请求 context 被 cancel 才返回 error。
	body := monitorBody(&ctxBoundReader{ctx: ctx}, 50*time.Millisecond, cancel)
	defer body.Close()
	if _, err := body.Read(make([]byte, 16)); err == nil {
		t.Fatal("expect read error after idle cutoff")
	}
}

// TestMonitorBodyRenewsOnActivity 持续活跃（周期吐数据，总时长 > idle）→ 流不被掐。
func TestMonitorBodyRenewsOnActivity(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	// 每 30ms 吐 1 字节；idle=80ms。总读 10 字节耗时 300ms > idle：
	// 若空闲续命失效（绝对 deadline 语义）早在 80ms 就被掐断。
	body := monitorBody(nopCloserBody{Reader: periodicReader{period: 30 * time.Millisecond}}, 80*time.Millisecond, cancel)
	defer body.Close()
	buf := make([]byte, 1)
	for i := 0; i < 10; i++ {
		if _, err := io.ReadFull(body, buf); err != nil {
			t.Fatalf("read %d: %v (active stream must not be cut)", i, err)
		}
	}
}

// TestMonitorBodyDisabledWhenIdleZero idle<=0 直接返回原底流。
func TestMonitorBodyDisabledWhenIdleZero(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	rc := nopCloserBody{Reader: &oneByteReader{}}
	out := monitorBody(rc, 0, cancel)
	if _, ok := out.(nopCloserBody); !ok {
		t.Fatalf("idle<=0 should return underlying body verbatim, got %T", out)
	}
	buf := make([]byte, 1)
	if _, err := out.Read(buf); err != nil || buf[0] != 'a' {
		t.Fatalf("read=%q err=%v", buf, err)
	}
}

// TestMonitorBodyCloseStopsGoroutine Close 停掉 goroutine，无泄漏（等效监控循环 + 短周期）。
func TestMonitorBodyCloseStopsGoroutine(t *testing.T) {
	m := &idleMonitoringBody{
		rc:       &ctxBoundReader{ctx: context.Background()},
		lastRead: time.Now(),
		stopCh:   make(chan struct{}),
		cancel:   func() {},
	}
	stopped := make(chan struct{})
	go func() {
		tk := time.NewTicker(idleTick(40 * time.Millisecond))
		defer tk.Stop()
		for {
			select {
			case <-m.stopCh:
				close(stopped)
				return
			case <-tk.C:
			}
		}
	}()
	m.Close()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("goroutine not stopped after Close")
	}
}

// —— helpers ——

// ctxBoundReader 模拟 net/http resp.Body：Read 阻塞在 ctx.Done() 上，ctx cancel 后返回错误。
type ctxBoundReader struct{ ctx context.Context }

func (r *ctxBoundReader) Read([]byte) (int, error) {
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

func (r *ctxBoundReader) Close() error { return nil }

type periodicReader struct{ period time.Duration }

func (r periodicReader) Read(p []byte) (int, error) {
	time.Sleep(r.period)
	p[0] = 'x'
	return 1, nil
}

type oneByteReader struct{ done bool }

func (r *oneByteReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	r.done = true
	p[0] = 'a'
	return 1, nil
}

type nopCloserBody struct{ io.Reader }

func (nopCloserBody) Close() error { return nil }

// TestStreamConnReusedAfterDone 流读到 [DONE] 就关闭（StreamHint 的读法）后，连接必须
// 回到池里复用：Close 先读掉 chunked 结束块，否则 Transport 每次都要重新 TCP+TLS——
// 手机端这就是「每次都重新拨号、偶发 dial 超时」的放大器。
func TestStreamConnReusedAfterDone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, f := range []string{`data: {"choices":[{"delta":{"content":"hi"}}]}`, "data: [DONE]"} {
			_, _ = io.WriteString(w, f+"\n\n")
			w.(http.Flusher).Flush()
		}
		// 上游在 [DONE] 之后过一会儿才发 chunked 结束块：读者在这之前就已关闭。
		time.Sleep(20 * time.Millisecond)
	}))
	defer srv.Close()
	cl := &http.Client{Transport: newTransport()}
	defer cl.CloseIdleConnections()

	stream := func() (reused bool) {
		ctx, cancel := context.WithCancel(context.Background())
		ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused = i.Reused }})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, nil)
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body := monitorBody(resp.Body, time.Minute, cancel)
		br := bufio.NewReader(body)
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				t.Fatalf("没读到 [DONE]：%v", err)
			}
			if strings.TrimSpace(line) == "data: [DONE]" {
				break
			}
		}
		body.Close()
		return reused
	}
	stream()
	for i := 0; i < 3; i++ {
		if !stream() {
			t.Fatalf("第 %d 次流式请求没有复用连接（Close 未读掉流尾？）", i+2)
		}
	}
}

// TestCloseIdempotent Close 必须幂等：第二次不再读底流、不再取消。
func TestCloseIdempotent(t *testing.T) {
	src := &countingBody{}
	b := monitorBody(src, time.Minute, func() {})
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	firstReads := src.reads.Load()
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if got := src.reads.Load(); got != firstReads {
		t.Fatalf("第二次 Close 又读了底流：reads %d → %d", firstReads, got)
	}
	if src.closes.Load() != 1 {
		t.Fatalf("底流 Close 次数=%d want 1", src.closes.Load())
	}
}

// countingBody 统计 Read/Close 次数（Close 幂等测试用）。
type countingBody struct {
	reads  atomic.Int64
	closes atomic.Int64
}

func (c *countingBody) Read(p []byte) (int, error) {
	c.reads.Add(1)
	return 0, io.EOF
}

func (c *countingBody) Close() error {
	c.closes.Add(1)
	return nil
}
