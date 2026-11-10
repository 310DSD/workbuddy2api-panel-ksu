// bodylimit.go 入站请求体的安全上限（吸收 workbuddy2api-hub 的 WB_MAX_PAYLOAD_BYTES）。
//
// 为什么不是「预拦截」：`server.max_body_mb` 那条紧上限（8MB）已经因为多图/长会话被
// 移除过（73fe1f895：大请求交上游自然响应，上游的错误信息更具体）。这里只挡一类情况
// ——大到足以把进程读死的上传：io.ReadAll 无界，带 key 的客户端（或跑飞的脚本）一次
// 几百 MB 的 body 就能在 2GB 机器上把网关连同伴生面板一起 OOM。上限因此刻意远高于
// 真实会话（长会话多图 base64 实测在几 MB 量级），只当护栏，不当内容策略。
//
// 超限时的两个动作缺一不可：先排空有限字节、再回 413。直接 return 会让 net/http 关掉
// 连接，客户端往往只看到 connection reset，看不到那份 413（hub #799 的同款坑）。
package server

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"
)

// defaultMaxPayloadBytes 缺省上限。允许范围由配置层校验（server.max_payload_bytes
// 8–512 MiB），这里只兜「没配」。
const defaultMaxPayloadBytes = 64 << 20

// bodyLimitCtxKey 标记「内部转换后的 body」：/v1/messages、/v1/responses 先按
// 客户端原始 body 扣一次上限，再翻译成 chat body 调 chatCompletions；后者若再
// 套同一上限，接近上限的合法请求会因转换膨胀被二次 413。
type bodyLimitCtxKey struct{}

// withSkipBodyLimit 在请求 context 上标记「不再套入站上限」。
func withSkipBodyLimit(ctx context.Context) context.Context {
	return context.WithValue(ctx, bodyLimitCtxKey{}, true)
}

// bodyReadError 读体失败。TooLarge 时调用方按各自协议的形状回 413，其余按既有的
// 400 invalid_request 处理（与改动前的 "read body: …" 文案一致）。
type bodyReadError struct {
	TooLarge bool
	Limit    int64
	Err      error
}

func (e *bodyReadError) Error() string {
	if e.TooLarge {
		return "request body exceeds " + strconv.FormatInt(e.Limit, 10) + " bytes (server.max_payload_bytes)"
	}
	if e.Err == nil {
		return "read body"
	}
	return "read body: " + e.Err.Error()
}

// readBody 读入请求体并施加安全上限：最多读 limit+1 字节，多出来的那一个字节就是
// 「超限」的证据。声明了 Content-Length 的超大上传与块上传在这里是同一条路径——
// 不去看头，因为头可以撒谎，读进去的字节不会。
func (h *Handler) readBody(w http.ResponseWriter, r *http.Request) ([]byte, *bodyReadError) {
	limit := h.maxPayload()
	if v, _ := r.Context().Value(bodyLimitCtxKey{}).(bool); v {
		// 内部转换后的 body 已按原始请求扣过上限，这里只防失控（512MiB 硬护栏）。
		limit = 512 << 20
	}
	// 声明了超大 Content-Length：不必先读满 limit 才判——直接回 413 并关连接，
	// 避免一次 64MiB 上传被完整读进内存（客户端可能继续发，drain 只读固定上限）。
	if r.ContentLength > limit {
		w.Header().Set("Connection", "close")
		drainBody(w, r, 4<<10)
		return nil, &bodyReadError{TooLarge: true, Limit: limit}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if int64(len(body)) > limit {
		drainBody(w, r, 4<<10)
		return nil, &bodyReadError{TooLarge: true, Limit: limit}
	}
	if err != nil {
		return nil, &bodyReadError{Err: err}
	}
	return body, nil
}

// drainBody 排空剩余上传（读满 limit 字节或 2s 到点即停）。限时是为了不让一个慢速
// 客户端把连接和 goroutine 拖住。
func drainBody(w http.ResponseWriter, r *http.Request, maxDrain int64) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _ = io.CopyN(io.Discard, r.Body, maxDrain)
}

// writeBodyError 按协议的两种错误形状回包（OpenAI / Anthropic）。
func (h *Handler) writeBodyError(w http.ResponseWriter, berr *bodyReadError, anthropic bool) {
	status := http.StatusBadRequest
	code, typ := "invalid_request", "invalid_request_error"
	if berr.TooLarge {
		status = http.StatusRequestEntityTooLarge
		code = "payload_too_large"
	}
	if anthropic {
		writeAnthropicError(w, status, typ, berr.Error())
		return
	}
	writeOpenAIError(w, status, code, berr.Error())
}

func (h *Handler) maxPayload() int64 {
	if h.cfg.MaxPayloadBytes > 0 {
		return h.cfg.MaxPayloadBytes
	}
	return defaultMaxPayloadBytes
}
