package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestVersionStringsDeriveFromAppVersion 锁定 N1 的修复口径：窗口标题、
// CLI 横幅、日志标题在中英两套文案中都必须以 "v"+appVersion 结尾，
// 不许再出现散落的硬编码版本号。
func TestVersionStringsDeriveFromAppVersion(t *testing.T) {
	wantSuffix := "v" + appVersion
	for name, table := range map[string]map[string]string{"zh": zhStrings, "en": enStrings} {
		for _, key := range []string{"win_title", "cli_banner_title", "log_title"} {
			got, ok := table[key]
			if !ok {
				t.Fatalf("%s 文案缺少 %s", name, key)
			}
			if !strings.HasSuffix(got, wantSuffix) {
				t.Errorf("%s.%s = %q，应以 %q 结尾（版本号须来自 appVersion）", name, key, got, wantSuffix)
			}
		}
	}
}

// TestAppVersionMatchesMygoJSON 要求代码里的 appVersion 与 mygo build 的
// 配置文件 mygo.json 的 version 完全一致：发版时只许两处同改，不许漂移。
func TestAppVersionMatchesMygoJSON(t *testing.T) {
	raw, err := os.ReadFile("mygo.json")
	if err != nil {
		t.Fatalf("读取 mygo.json 失败: %v", err)
	}
	var cfg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("解析 mygo.json 失败: %v", err)
	}
	if cfg.Version != appVersion {
		t.Errorf("mygo.json version = %q，与 appVersion = %q 不一致", cfg.Version, appVersion)
	}
}

// TestAppVersionMatchesVersionRC 要求 version.rc 的 FILEVERSION 与
// FileVersion 串和 appVersion 一致（四段式，末段为 0）。
func TestAppVersionMatchesVersionRC(t *testing.T) {
	raw, err := os.ReadFile("version.rc")
	if err != nil {
		t.Fatalf("读取 version.rc 失败: %v", err)
	}
	rc := string(raw)
	quadComma := strings.ReplaceAll(appVersion, ".", ",") + ",0"
	if !strings.Contains(rc, "FILEVERSION     "+quadComma) {
		t.Errorf("version.rc 的 FILEVERSION 应为 %s（与 appVersion %s 一致）", quadComma, appVersion)
	}
	quadDot := appVersion + ".0"
	if !strings.Contains(rc, `"FileVersion",      "`+quadDot+`\0"`) {
		t.Errorf("version.rc 的 FileVersion 应为 %s（与 appVersion %s 一致）", quadDot, appVersion)
	}
	if !strings.Contains(rc, "PRODUCTVERSION  "+quadComma) {
		t.Errorf("version.rc 的 PRODUCTVERSION 应为 %s（与 appVersion %s 一致）", quadComma, appVersion)
	}
	if !strings.Contains(rc, `"ProductVersion",   "`+quadDot+`\0"`) {
		t.Errorf("version.rc 的 ProductVersion 应为 %s（与 appVersion %s 一致）", quadDot, appVersion)
	}
}
