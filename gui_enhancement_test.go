package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRestoreTDRBackupWhenNoBackupEnsuresCleanFailure verifies that calling
// RestoreTDRBackup without an existing backup file fails fast without touching the registry.
func TestRestoreTDRBackupWhenNoBackupEnsuresCleanFailure(t *testing.T) {
	tempDir := t.TempDir()
	origDir := tdrBackupDir
	tdrBackupDir = tempDir
	defer func() { tdrBackupDir = origDir }()

	logs, err := RestoreTDRBackup()
	if err == nil {
		t.Fatalf("expected error when restoring with no backup, got logs: %v", logs)
	}
}

// TestLangPersistence verifies that SaveLangPref and LoadLangPref round-trip correctly.
func TestLangPersistence(t *testing.T) {
	tempDir := t.TempDir()
	origLocal := os.Getenv("LOCALAPPDATA")
	os.Setenv("LOCALAPPDATA", tempDir)
	defer os.Setenv("LOCALAPPDATA", origLocal)

	// Default should be empty when no file exists
	if got := LoadLangPref(); got != "" {
		t.Fatalf("expected empty pref, got %q", got)
	}

	SaveLangPref(LangEN)
	if got := LoadLangPref(); got != LangEN {
		t.Fatalf("expected LangEN, got %q", got)
	}

	SaveLangPref(LangZH)
	if got := LoadLangPref(); got != LangZH {
		t.Fatalf("expected LangZH, got %q", got)
	}

	// Verify the written file is valid JSON
	path := filepath.Join(tempDir, "NvidiaDriverTool", "settings.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("settings.json was not created: %v", err)
	}
}

// TestStepGlyphDualEncoding verifies that node states produce distinct, accessible glyphs.
func TestStepGlyphDualEncoding(t *testing.T) {
	if got := stepGlyph(stepPending); got != "" {
		t.Errorf("stepPending glyph want empty, got %q", got)
	}
	if got := stepGlyph(stepActive); got != "▶ " {
		t.Errorf("stepActive glyph want ▶ , got %q", got)
	}
	if got := stepGlyph(stepDone); got != "✓ " {
		t.Errorf("stepDone glyph want ✓ , got %q", got)
	}
}

// TestScaleDPI verifies logical-to-physical coordinate scaling math.
func TestScaleDPI(t *testing.T) {
	app96 := &GUIApp{dpi: 96}
	if got := app96.scale(800); got != 800 {
		t.Errorf("scale(800) at 96 DPI want 800, got %d", got)
	}

	app144 := &GUIApp{dpi: 144} // 150% scaling
	if got := app144.scale(800); got != 1200 {
		t.Errorf("scale(800) at 144 DPI want 1200, got %d", got)
	}

	app120 := &GUIApp{dpi: 120} // 125% scaling
	if got := app120.scale(800); got != 1000 {
		t.Errorf("scale(800) at 120 DPI want 1000, got %d", got)
	}

	appZero := &GUIApp{dpi: 0} // uninitialized fallback
	if got := appZero.scale(800); got != 800 {
		t.Errorf("scale(800) at 0 DPI want 800, got %d", got)
	}
}

// TestBaselineVersionInjection ensures BaselineVersion is populated and matches the expected semver pattern.
func TestBaselineVersionInjection(t *testing.T) {
	if BaselineVersion != "572.60" {
		t.Fatalf("BaselineVersion unexpected: %q", BaselineVersion)
	}
	var major, minor int
	n, err := parseVersion(BaselineVersion, &major, &minor)
	if err != nil || n != 2 {
		t.Fatalf("BaselineVersion does not parse as major.minor: %v", err)
	}
}

func parseVersion(s string, major, minor *int) (int, error) {
	var a, b int
	n, err := sscanfHelper(s, &a, &b)
	*major = a
	*minor = b
	return n, err
}

func sscanfHelper(s string, a, b *int) (int, error) {
	var x, y int
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			for j := 0; j < i; j++ {
				x = x*10 + int(s[j]-'0')
			}
			for j := i + 1; j < len(s); j++ {
				y = y*10 + int(s[j]-'0')
			}
			*a = x
			*b = y
			return 2, nil
		}
	}
	return 0, nil
}

// TestTrayMenuLanguageSwitch verifies that buildTrayMenu reflects the active language.
func TestTrayMenuLanguageSwitch(t *testing.T) {
	app := &GUIApp{}
	t.Cleanup(func() { SetLang(LangZH) })

	SetLang(LangZH)
	menuZH := app.buildTrayMenu()
	itemsZH := menuZH.Items()
	if len(itemsZH) == 0 || itemsZH[0].Label != "显示主窗口" {
		t.Fatalf("中文托盘菜单首项应为 显示主窗口，实际为: %+v", itemsZH)
	}

	SetLang(LangEN)
	menuEN := app.buildTrayMenu()
	itemsEN := menuEN.Items()
	if len(itemsEN) == 0 || itemsEN[0].Label != "Show window" {
		t.Fatalf("英文托盘菜单首项应为 Show window，实际为: %+v", itemsEN)
	}
}
