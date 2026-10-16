package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// i18n
// ---------------------------------------------------------------------------

// TestI18nCompleteness ensures every key exists in both languages.
func TestI18nCompleteness(t *testing.T) {
	for k := range zhStrings {
		if _, ok := enStrings[k]; !ok {
			t.Errorf("key %q missing in enStrings", k)
		}
	}
	for k := range enStrings {
		if _, ok := zhStrings[k]; !ok {
			t.Errorf("key %q missing in zhStrings", k)
		}
	}
}

// TestNoChineseLeakInEnglish ensures English values contain no CJK characters,
// except the intentional language-toggle label.
func TestNoChineseLeakInEnglish(t *testing.T) {
	for k, v := range enStrings {
		if k == "btn_lang" {
			continue // shows the target language on purpose
		}
		for _, ch := range v {
			if ch >= 0x4E00 && ch <= 0x9FFF {
				t.Errorf("enStrings[%q] leaks Chinese: %q", k, v)
				break
			}
		}
	}
}

// TestT verifies T() returns language-appropriate strings and falls back sanely.
func TestT(t *testing.T) {
	defer SetLang(LangZH)
	SetLang(LangEN)
	if got := T("btn_download"); got != enStrings["btn_download"] {
		t.Errorf("EN T(btn_download)=%q", got)
	}
	SetLang(LangZH)
	if got := T("btn_download"); got != zhStrings["btn_download"] {
		t.Errorf("ZH T(btn_download)=%q", got)
	}
	if got := T("nonexistent_key_xyz"); got != "nonexistent_key_xyz" {
		t.Errorf("unknown key should echo itself, got %q", got)
	}
}

// TestManualPopupStrings ensures the manual-download popup mentions the official page.
func TestManualPopupStrings(t *testing.T) {
	for name, set := range map[string]map[string]string{"zh": zhStrings, "en": enStrings} {
		body := set["popup_manual_body"]
		if set["popup_manual_title"] == "" || body == "" {
			t.Errorf("%s: popup strings empty", name)
		}
		if !strings.Contains(body, "nvidia.com") {
			t.Errorf("%s: popup body missing official URL", name)
		}
	}
}

// ---------------------------------------------------------------------------
// installer / driver-name scoring
// ---------------------------------------------------------------------------

func TestScoreDriverName(t *testing.T) {
	cases := []struct {
		name         string
		wantPositive bool
	}{
		{"572.60-desktop-win10-win11-64bit-international-dch-whql.exe", true},
		{"616.92-desktop-win10-win11-64bit-international-dch-whql.exe", true},
		{"nvidia-geforce-551.23-desktop.exe", true},
		{"NVIDIA RTX 4000 Ada driver.exe", true},
		{"nvidiadrivertool.exe", false}, // our own tool excluded
		{"nvidia-inspector.exe", false},
		{"chrome_setup.exe", false},
		{"random.exe", false},
		{"readme.exe", false},
	}
	for _, c := range cases {
		got := scoreDriverName(strings.ToLower(c.name))
		if c.wantPositive && got == 0 {
			t.Errorf("expected positive score for %q, got 0", c.name)
		}
		if !c.wantPositive && got != 0 {
			t.Errorf("expected zero score for %q, got %d", c.name, got)
		}
	}
}

func TestContainsVersionLike(t *testing.T) {
	if !containsVersionLike("572.60") {
		t.Error("572.60 should be version-like")
	}
	if !containsVersionLike("driver-616.92-desktop") {
		t.Error("embedded version should match")
	}
	if containsVersionLike("12.34") {
		t.Error("two-digit major should not match the 3.x pattern")
	}
	if containsVersionLike("noversion") {
		t.Error("plain text should not match")
	}
}

// TestFindLatestDriverInDownloads creates a temp dir with decoys + a driver
// and verifies the best candidate is chosen.
func TestFindLatestDriverInDownloads(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"chrome_setup.exe":  "x",
		"notes.txt":         "x",
		"616.92-desktop-win10-win11-64bit-international-dch-whql.exe": "driver",
	}
	for name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	got := FindLatestDriverInDownloads(dir)
	if !strings.HasSuffix(got, "dch-whql.exe") {
		t.Errorf("expected the whql driver, got %q", got)
	}
	// empty dir
	empty := t.TempDir()
	if FindLatestDriverInDownloads(empty) != "" {
		t.Error("empty dir should return empty string")
	}
}

// ---------------------------------------------------------------------------
// downloader
// ---------------------------------------------------------------------------

func TestResolveFileNameDirectURL(t *testing.T) {
	raw := "https://us.download.nvidia.com/Windows/616.92/616.92-desktop.exe"
	got := resolveFileName(raw, nil)
	if got != "616.92-desktop.exe" {
		t.Errorf("direct URL basename wrong: %q", got)
	}
}

func TestShouldSuggestManualPage(t *testing.T) {
	consecutiveDownloadFailures = 0
	if ShouldSuggestManualPage() {
		t.Error("should not suggest at 0 failures")
	}
	consecutiveDownloadFailures = maxConsecutiveFailures - 1
	if ShouldSuggestManualPage() {
		t.Error("should not suggest below threshold")
	}
	consecutiveDownloadFailures = maxConsecutiveFailures
	if !ShouldSuggestManualPage() {
		t.Error("should suggest at threshold")
	}
	consecutiveDownloadFailures = 0
}

// ---------------------------------------------------------------------------
// detector helpers
// ---------------------------------------------------------------------------

func TestParseWindowsDriverVersion(t *testing.T) {
	cases := map[string]string{
		"32.0.16.1692": "616.92",
		"31.0.15.5123": "551.23",
	}
	for in, want := range cases {
		if got := parseWindowsDriverVersion(in); got != want {
			t.Errorf("parseWindowsDriverVersion(%q)=%q want %q", in, got, want)
		}
	}
}

func TestCheckCUDA129Compliance(t *testing.T) {
	cases := []struct {
		ver  string
		need bool
	}{
		{"616.92", false},
		{"572.60", false},
		{"572.61", false},
		{"572.59", true},
		{"551.23", true},
		{"", true},
	}
	for _, c := range cases {
		info := &LocalGPUInfo{DriverVersion: c.ver}
		checkCUDA129Compliance(info)
		if info.NeedsUpgrade != c.need {
			t.Errorf("ver %q: NeedsUpgrade=%v want %v", c.ver, info.NeedsUpgrade, c.need)
		}
	}
}

// TestDetectGPUBusyProcesses ensures results stay within the watchlist and exclude self.
func TestDetectGPUBusyProcesses(t *testing.T) {
	got := DetectGPUBusyProcesses()
	watch := map[string]bool{}
	for _, p := range gpuBusyProcesses {
		watch[p] = true
	}
	self := strings.ToLower(filepath.Base(os.Args[0]))
	for _, p := range got {
		if !watch[p] {
			t.Errorf("unexpected process %q not in watchlist", p)
		}
		if p == self {
			t.Errorf("returned self process %q", p)
		}
	}
	t.Logf("busy processes: %v", got)
}

// ---------------------------------------------------------------------------
// log coloring (pure function, no GUI needed)
// ---------------------------------------------------------------------------

func TestLogColor(t *testing.T) {
	cases := []struct {
		msg  string
		want uint32
	}{
		{"[ERROR] download failed", colError},
		{"[WARN] low version", colWarn},
		{"[HINT] something", colWarn},
		{"[OK] driver found", colOK},
		{"[SUCCESS] done", colOK},
		{"[URL] https://example.com", colURL},
		{"[INFO] normal message", colInfo},
	}
	for _, c := range cases {
		if got := logColor(c.msg); got != c.want {
			t.Errorf("logColor(%q)=%#x want %#x", c.msg, got, c.want)
		}
	}
}

func TestComputeFileSHA256(t *testing.T) {
	tmpFile := filepath.Join(t.TempDir(), "test_sha.bin")
	if err := os.WriteFile(tmpFile, []byte("hello nvidia driver tool"), 0644); err != nil {
		t.Fatal(err)
	}
	hash, err := computeFileSHA256(tmpFile)
	if err != nil {
		t.Fatalf("computeFileSHA256 failed: %v", err)
	}
	want := "f269fe9655e23e3006f7c69d2a1749972fa45ac40de8065d80c1e3455c8908ca"
	if hash != want {
		t.Fatalf("hash mismatch: got %s, want %s", hash, want)
	}
}

func TestDefaultDownloadDir(t *testing.T) {
	dir := defaultDownloadDir()
	if dir == "" {
		t.Fatal("expected non-empty download dir")
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("expected absolute path, got %q", dir)
	}
	if !strings.HasSuffix(dir, "Downloads") {
		t.Fatalf("expected suffix 'Downloads', got %q", dir)
	}
}
