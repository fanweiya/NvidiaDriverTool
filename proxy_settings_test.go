package main

import (
	"os"
	"testing"
)

// TestSaveProxyNonManualPreservesSavedAddress (#468)：非 manual 模式保存时，
// 输入框里的残留文本未经校验，不得覆写已保存的手动代理地址。
func TestSaveProxyNonManualPreservesSavedAddress(t *testing.T) {
	tempDir := t.TempDir()
	origLocal := os.Getenv("LOCALAPPDATA")
	os.Setenv("LOCALAPPDATA", tempDir)
	defer os.Setenv("LOCALAPPDATA", origLocal)

	SaveProxySettings("manual", "http://127.0.0.1:8080")

	for _, mode := range []string{"system", "direct"} {
		app := &GUIApp{proxyMode: mode, proxyInput: "not a valid proxy :::"}
		app.saveProxy()
		s := loadSettings()
		if s.Proxy != "http://127.0.0.1:8080" {
			t.Fatalf("mode %q: settings.Proxy want %q, got %q", mode, "http://127.0.0.1:8080", s.Proxy)
		}
		if s.ProxyMode != mode {
			t.Fatalf("mode %q: settings.ProxyMode want %q, got %q", mode, mode, s.ProxyMode)
		}
	}

	// 正向对照：manual 模式下合法地址仍正常保存。
	app := &GUIApp{proxyMode: "manual", proxyInput: "http://127.0.0.1:9090"}
	app.saveProxy()
	if s := loadSettings(); s.Proxy != "http://127.0.0.1:9090" || s.ProxyMode != "manual" {
		t.Fatalf("manual save want proxy %q mode %q, got %+v", "http://127.0.0.1:9090", "manual", s)
	}
}

// TestRestoreSettingsInputsOnDiscard (#477)：放弃修改时输入框恢复为已保存的值，
// 而不是只清脏标志、留着编辑后的文本。
func TestRestoreSettingsInputsOnDiscard(t *testing.T) {
	tempDir := t.TempDir()
	origLocal := os.Getenv("LOCALAPPDATA")
	os.Setenv("LOCALAPPDATA", tempDir)
	defer os.Setenv("LOCALAPPDATA", origLocal)

	SaveProxySettings("manual", "http://127.0.0.1:8080")
	SaveSpeedLimit(512)

	app := &GUIApp{
		proxyMode:       "direct",
		proxyInput:      "edited garbage",
		speedLimitInput: "9999",
	}
	app.restoreSettingsInputs()
	if app.proxyMode != "manual" || app.proxyInput != "http://127.0.0.1:8080" {
		t.Fatalf("proxy want mode %q input %q, got mode %q input %q",
			"manual", "http://127.0.0.1:8080", app.proxyMode, app.proxyInput)
	}
	if app.speedLimitInput != "512" {
		t.Fatalf("speed limit want %q, got %q", "512", app.speedLimitInput)
	}
}
