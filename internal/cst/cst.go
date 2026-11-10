// Package cst 提供中国标准时间（UTC+8，无夏令时）的固定时区与当前时间。
//
// 用 FixedZone 而不是 LoadLocation("Asia/Shanghai")：手机/容器里常常没有 tzdata，
// LoadLocation 会失败并静默回 UTC，按自然日切日志/签到会整体错 8 小时。
package cst

import "time"

// Loc 中国标准时间（UTC+8）。
var Loc = time.FixedZone("CST", 8*60*60)

// Now 当前 CST 时间。
func Now() time.Time { return time.Now().In(Loc) }
