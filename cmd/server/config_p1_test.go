package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestP1ConfigDefaults 新增配置项的默认值：body 上限 64 MiB、风控暂停 30 分钟、
// 面板日志落盘开启、选号策略缺省 weighted。
func TestP1ConfigDefaults(t *testing.T) {
	c := Default()
	if err := c.normalize(); err != nil {
		t.Fatal(err)
	}
	if c.Server.MaxPayloadBytes != 64<<20 {
		t.Errorf("max_payload_bytes=%d want 64MiB", c.Server.MaxPayloadBytes)
	}
	if c.RestrictionHoldDur != 30*time.Minute {
		t.Errorf("restriction hold=%v want 30m", c.RestrictionHoldDur)
	}
	if !c.Logging.PanelLogEnabled || c.Logging.PanelLogRetentionDays != 7 || c.Logging.PanelLogMaxMB != 50 {
		t.Errorf("panel log defaults=%+v", c.Logging)
	}
	if c.Pool.SelectionStrategy != "" && c.Pool.SelectionStrategy != "weighted" {
		t.Errorf("selection_strategy=%q want empty/weighted", c.Pool.SelectionStrategy)
	}
}

// TestP1ConfigOverrides 显式 0 = 关闭风控暂停；body 上限越界要报错；
// 选号策略按文件值解析。
func TestP1ConfigOverrides(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "c.json")
	if err := os.WriteFile(fp, []byte(`{
		"server":{"max_payload_bytes":16777216},
		"upstream":{"restriction_hold_seconds":0},
		"pool":{"selection_strategy":"round_robin"}
	}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(fp)
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.MaxPayloadBytes != 16<<20 {
		t.Errorf("max_payload_bytes=%d want 16MiB", c.Server.MaxPayloadBytes)
	}
	if c.RestrictionHoldDur != 0 {
		t.Errorf("restriction hold=%v want 0（显式关闭）", c.RestrictionHoldDur)
	}
	if c.Pool.SelectionStrategy != "round_robin" {
		t.Errorf("selection_strategy=%q", c.Pool.SelectionStrategy)
	}

	fp2 := filepath.Join(dir, "bad.json")
	os.WriteFile(fp2, []byte(`{"server":{"max_payload_bytes":1024}}`), 0o600)
	if _, err := Load(fp2); err == nil {
		t.Error("max_payload_bytes < 8MiB 应报错")
	}
}

// TestRestartRequiredFieldsIncludeP1 新配置项都在启动期装配（Handler/LogStore），
// 面板保存后必须提示重启，不能静默认为已生效。
func TestRestartRequiredFieldsIncludeP1(t *testing.T) {
	c := Default()
	got := map[string]bool{}
	for _, f := range restartRequiredFields(c) {
		got[f] = true
	}
	for _, f := range []string{
		"server.max_payload_bytes",
		"upstream.restriction_hold_seconds",
		"logging.panel_log_enabled",
		"logging.panel_log_retention_days",
		"logging.panel_log_max_mb",
	} {
		if !got[f] {
			t.Errorf("restartRequiredFields 缺 %s", f)
		}
	}
}
