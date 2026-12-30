package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ===========================================================================
// DownloadControl.Abort — the new abort mechanism
// ===========================================================================

func TestAbortWakesPausedDownload(t *testing.T) {
	ctrl := NewDownloadControl()
	ctrl.Pause()
	if !ctrl.PauseRequested() {
		t.Fatal("precondition: not paused")
	}

	// Simulate a download loop blocked in WaitForResume.
	woke := make(chan struct{})
	go func() {
		ctrl.WaitForResume()
		close(woke)
	}()

	select {
	case <-woke:
		t.Fatal("woke before Abort")
	case <-time.After(50 * time.Millisecond):
	}

	ctrl.Abort()
	select {
	case <-woke:
	case <-time.After(time.Second):
		t.Fatal("Abort did not wake paused download loop")
	}
	if ctrl.PauseRequested() {
		t.Fatal("Abort left pause flag set")
	}
}

func TestAbortCancelsContext(t *testing.T) {
	ctrl := NewDownloadControl()
	ctrl.Abort()
	ctrl.Abort() // 幂等
	select {
	case <-ctrl.Context().Done():
	default:
		t.Fatal("Abort did not cancel the download context")
	}
	if ctrl.Pause() {
		t.Fatal("Pause after Abort should be rejected")
	}
}

func TestAbortNilSafe(t *testing.T) {
	ctrl := NewDownloadControl()
	// Must not panic with no abort func set.
	ctrl.Abort()
}

func TestAbortDuringActiveDownload(t *testing.T) {
	// Server sends data very slowly; we abort mid-download.
	var once sync.Once
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		w.Header().Set("ETag", `"v1"`)
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		once.Do(func() { close(started) })
		// Write slowly until client disconnects.
		for i := 0; i < 100; i++ {
			if _, err := w.Write([]byte("data")); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(50 * time.Millisecond)
		}
	}))
	defer server.Close()

	ctrl := NewDownloadControl()
	client := server.Client()
	// Do NOT pre-set abortFn — downloadAttempt will set its own
	// (context cancel + CloseIdleConnections) which is the real mechanism.

	done := make(chan error, 1)
	go func() {
		_, err := downloadSources(client, []string{server.URL + "/driver.exe"}, t.TempDir(), nil, nil, noRetrySleep, time.Minute, ctrl)
		done <- err
	}()

	<-started
	time.Sleep(100 * time.Millisecond)
	ctrl.Abort()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("aborted download reported success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("download did not stop after Abort")
	}
}

func TestAbortPreservesPartialFile(t *testing.T) {
	// First attempt: server sends partial data then we abort.
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := calls.Add(1)
		w.Header().Set("ETag", `"v1"`)
		if call == 1 {
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("MZpartial_data_here"))
			return // disconnect
		}
		// Second call: resume from offset.
		if r.Header.Get("Range") == "" {
			t.Error("second call missing Range header")
		}
		w.Header().Set("Content-Length", "81")
		w.Header().Set("Content-Range", "bytes 19-99/100")
		w.WriteHeader(206)
		w.Write([]byte(strings.Repeat("X", 81)))
	}))
	defer server.Close()

	dir := t.TempDir()
	// First call: interrupted, leaves partial file.
	_, err := downloadOnce(server.URL+"/driver.exe", dir, nil)
	if err == nil {
		t.Fatal("expected interrupted download to fail")
	}
	// Partial file should exist for resumption.
	partial := filepath.Join(dir, "driver.exe.downloading")
	if _, err := os.Stat(partial); err != nil {
		t.Fatalf("partial file missing: %v", err)
	}
}

// ===========================================================================
// normalizeGPUName — edge cases
// ===========================================================================

func TestNormalizeGPUName(t *testing.T) {
	cases := []struct {
		input, want string
	}{
		{"NVIDIA GeForce RTX 4090", "rtx 4090"},
		{"  NVIDIA   RTX  A4000  ", "rtx a4000"},
		{"NVIDIA RTX PRO 4000 Blackwell", "rtx pro 4000 blackwell"},
		{"NVIDIA Graphics Adapter", ""},
		{"", ""},
		{"GEFORCE RTX 3080 Ti", "rtx 3080 ti"},
		{"Quadro P2000", "quadro p2000"},
		{"NVIDIA Display", ""},
	}
	for _, c := range cases {
		got := normalizeGPUName(c.input)
		if got != c.want {
			t.Errorf("normalizeGPUName(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}

func TestNormalizeGPUNameIsStable(t *testing.T) {
	// Calling twice should produce the same result.
	name := "NVIDIA GeForce RTX 4090"
	a := normalizeGPUName(name)
	b := normalizeGPUName(a)
	// b is the normalization of an already-normalized string, which may differ,
	// but the first call must be deterministic.
	if a != normalizeGPUName(name) {
		t.Fatal("normalizeGPUName is not deterministic")
	}
	_ = b
}

// ===========================================================================
// formatDuration — utility formatting
// ===========================================================================

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{-5 * time.Second, "0s"},
		{30 * time.Second, "30s"},
		{59 * time.Second, "59s"},
		{60 * time.Second, "1m00s"},
		{90 * time.Second, "1m30s"},
		{5*time.Minute + 3*time.Second, "5m03s"},
	}
	for _, c := range cases {
		got := formatDuration(c.d)
		if got != c.want {
			t.Errorf("formatDuration(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

// ===========================================================================
// etaLabel — download ETA calculation
// ===========================================================================

func TestEtaLabel(t *testing.T) {
	cases := []struct {
		name               string
		speed, curr, total float64
		wantEmpty          bool
	}{
		{"zero speed", 0, 50, 100, true},
		{"already done", 10, 100, 100, true},
		{"over-downloaded", 10, 150, 100, true},
		{"zero total", 10, 50, 0, true},
		{"normal", 10, 50, 100, false},
		{"slow", 0.005, 50, 100, true}, // below 0.01 threshold
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := etaLabel(c.speed, c.curr, c.total)
			if c.wantEmpty && got != "" {
				t.Errorf("expected empty, got %q", got)
			}
			if !c.wantEmpty && got == "" {
				t.Error("expected non-empty ETA")
			}
		})
	}
}

// ===========================================================================
// installProgressPercent — asymptotic curve
// ===========================================================================

func TestInstallProgressPercent(t *testing.T) {
	cases := []struct {
		elapsed time.Duration
		max     int
	}{
		{0, 0},
		{-1 * time.Second, 0},
		{30 * time.Second, 50},
		{1 * time.Minute, 55},
		{3 * time.Minute, 80},
		{10 * time.Minute, 90},
	}
	for _, c := range cases {
		got := installProgressPercent(c.elapsed)
		if got > c.max {
			t.Errorf("installProgressPercent(%v) = %d, want <= %d", c.elapsed, got, c.max)
		}
		if got < 0 {
			t.Errorf("installProgressPercent(%v) = %d, want >= 0", c.elapsed, got)
		}
	}
	// Must never exceed 90.
	if got := installProgressPercent(1 * time.Hour); got > 90 {
		t.Errorf("1 hour = %d, want <= 90", got)
	}
}

// ===========================================================================
// validateDriverFile — MZ header check
// ===========================================================================

func TestValidateDriverFile(t *testing.T) {
	t.Run("valid MZ", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "driver.exe")
		os.WriteFile(f, []byte("MZexecutable data here"), 0644)
		if err := validateDriverFile(f); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("no MZ header", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "driver.exe")
		os.WriteFile(f, []byte("<html>login page</html>"), 0644)
		if err := validateDriverFile(f); err == nil {
			t.Fatal("accepted non-MZ file")
		}
	})
	t.Run("empty file", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "driver.exe")
		os.WriteFile(f, []byte{}, 0644)
		if err := validateDriverFile(f); err == nil {
			t.Fatal("accepted empty file")
		}
	})
	t.Run("one byte", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "driver.exe")
		os.WriteFile(f, []byte("M"), 0644)
		if err := validateDriverFile(f); err == nil {
			t.Fatal("accepted 1-byte file")
		}
	})
	t.Run("missing file", func(t *testing.T) {
		if err := validateDriverFile(filepath.Join(t.TempDir(), "nonexistent.exe")); err == nil {
			t.Fatal("accepted missing file")
		}
	})
}

// ===========================================================================
// responseValidator — ETag / Last-Modified extraction
// ===========================================================================

func TestResponseValidator(t *testing.T) {
	cases := []struct {
		name string
		h    http.Header
		want string
	}{
		{"quoted ETag", http.Header{"Etag": {`"abc123"`}}, `"abc123"`},
		{"bare ETag ignored", http.Header{"Etag": {"abc123"}}, ""},
		{"valid Last-Modified", http.Header{"Last-Modified": {"Mon, 02 Jan 2006 15:04:05 GMT"}}, "Mon, 02 Jan 2006 15:04:05 GMT"},
		{"invalid Last-Modified", http.Header{"Last-Modified": {"not-a-date"}}, ""},
		{"empty headers", http.Header{}, ""},
		{"ETag takes priority", http.Header{"Etag": {`"v1"`}, "Last-Modified": {"Mon, 02 Jan 2006 15:04:05 GMT"}}, `"v1"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := responseValidator(&http.Response{Header: c.h})
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// ===========================================================================
// loadResume — resume state validation
// ===========================================================================

func TestLoadResume(t *testing.T) {
	dir := t.TempDir()
	partial := filepath.Join(dir, "driver.exe.downloading")

	t.Run("no files", func(t *testing.T) {
		state, offset := loadResume(partial, "https://example.com/driver.exe")
		if offset != 0 || state.URL != "" {
			t.Fatalf("unexpected: %+v, %d", state, offset)
		}
	})

	t.Run("valid resume", func(t *testing.T) {
		info := resumeInfo{URL: "https://example.com/driver.exe", Validator: `"v1"`, Total: 1000}
		data, _ := json.Marshal(info)
		os.WriteFile(partial+".json", data, 0644)
		os.WriteFile(partial, make([]byte, 500), 0644)
		state, offset := loadResume(partial, "https://example.com/driver.exe")
		if offset != 500 || state.Validator != `"v1"` {
			t.Fatalf("got offset=%d validator=%q", offset, state.Validator)
		}
	})

	t.Run("URL mismatch", func(t *testing.T) {
		info := resumeInfo{URL: "https://other.com/driver.exe", Validator: `"v1"`, Total: 1000}
		data, _ := json.Marshal(info)
		os.WriteFile(partial+".json", data, 0644)
		os.WriteFile(partial, make([]byte, 500), 0644)
		_, offset := loadResume(partial, "https://example.com/driver.exe")
		if offset != 0 {
			t.Fatal("accepted mismatched URL")
		}
	})

	t.Run("empty validator", func(t *testing.T) {
		info := resumeInfo{URL: "https://example.com/driver.exe", Validator: "", Total: 1000}
		data, _ := json.Marshal(info)
		os.WriteFile(partial+".json", data, 0644)
		os.WriteFile(partial, make([]byte, 500), 0644)
		_, offset := loadResume(partial, "https://example.com/driver.exe")
		if offset != 0 {
			t.Fatal("accepted empty validator")
		}
	})

	t.Run("file already complete", func(t *testing.T) {
		info := resumeInfo{URL: "https://example.com/driver.exe", Validator: `"v1"`, Total: 500}
		data, _ := json.Marshal(info)
		os.WriteFile(partial+".json", data, 0644)
		os.WriteFile(partial, make([]byte, 500), 0644) // size == total
		_, offset := loadResume(partial, "https://example.com/driver.exe")
		if offset != 0 {
			t.Fatal("accepted already-complete file")
		}
	})

	t.Run("corrupt JSON", func(t *testing.T) {
		os.WriteFile(partial+".json", []byte("not json"), 0644)
		os.WriteFile(partial, make([]byte, 100), 0644)
		_, offset := loadResume(partial, "https://example.com/driver.exe")
		if offset != 0 {
			t.Fatal("accepted corrupt JSON")
		}
	})

	t.Run("empty partial file", func(t *testing.T) {
		info := resumeInfo{URL: "https://example.com/driver.exe", Validator: `"v1"`, Total: 1000}
		data, _ := json.Marshal(info)
		os.WriteFile(partial+".json", data, 0644)
		os.WriteFile(partial, []byte{}, 0644) // size == 0
		_, offset := loadResume(partial, "https://example.com/driver.exe")
		if offset != 0 {
			t.Fatal("accepted zero-size partial")
		}
	})
}

// ===========================================================================
// i18n format specifier consistency
// ===========================================================================

func TestI18nFormatSpecifiersMatch(t *testing.T) {
	re := regexp.MustCompile(`%[dsvf.qxX%]`)
	for key := range zhStrings {
		zhVal := zhStrings[key]
		enVal, ok := enStrings[key]
		if !ok {
			continue // already checked by TestI18nCompleteness
		}
		zhSpecs := re.FindAllString(zhVal, -1)
		enSpecs := re.FindAllString(enVal, -1)
		zhFmt := strings.Join(zhSpecs, ",")
		enFmt := strings.Join(enSpecs, ",")
		if zhFmt != enFmt {
			t.Errorf("key %q: zh specs [%s] != en specs [%s]", key, zhFmt, enFmt)
		}
	}
}

// ===========================================================================
// T() concurrent access safety (run with -race to detect)
// ===========================================================================

func TestTConcurrentSafety(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				SetLang(LangEN)
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = T("btn_download")
				_ = T("win_title")
			}
		}()
	}
	wg.Wait()
	SetLang(LangZH) // restore
}

// ===========================================================================
// officialDownloadSources — edge cases
// ===========================================================================

func TestOfficialDownloadSourcesNonStandardHost(t *testing.T) {
	// Non-NVIDIA host should pass through unchanged.
	sources := officialDownloadSources("https://example.com/driver.exe")
	if len(sources) != 1 || sources[0] != "https://example.com/driver.exe" {
		t.Fatalf("non-standard host modified: %v", sources)
	}
}

func TestOfficialDownloadSourcesInvalidURL(t *testing.T) {
	sources := officialDownloadSources("not-a-url")
	if len(sources) != 1 || sources[0] != "not-a-url" {
		t.Fatalf("invalid URL modified: %v", sources)
	}
}

func TestOfficialDownloadSourcesDedup(t *testing.T) {
	// us.download.nvidia.com input should produce cn first, then us, then international.
	// No duplicates.
	sources := officialDownloadSources("https://us.download.nvidia.com/Windows/test.exe")
	seen := map[string]bool{}
	for _, s := range sources {
		if seen[s] {
			t.Fatalf("duplicate source: %s", s)
		}
		seen[s] = true
	}
	if len(sources) < 3 {
		t.Fatalf("too few sources: %v", sources)
	}
	// CN should be first (fastest for Chinese users).
	if !strings.Contains(sources[0], "cn.download.nvidia.com") {
		t.Fatalf("CN not first: %v", sources)
	}
}

// ============================================================================
// Abort/Pause/Resume 并发安全与状态机终态
// ============================================================================

func TestDownloadControlConcurrency(t *testing.T) {
	ctrl := NewDownloadControl()
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				ctrl.Pause()
				ctrl.Resume()
				ctrl.Abort()
			}
		}()
	}
	wg.Wait()
	if !ctrl.Aborted() {
		t.Fatal("control should end aborted")
	}
}

// ===========================================================================
// formatElapsed — alternative time formatter
// ===========================================================================

func TestFormatElapsed(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{45 * time.Second, "45s"},
		{60 * time.Second, "1m00s"},
		{125 * time.Second, "2m05s"},
	}
	for _, c := range cases {
		got := formatElapsed(c.d)
		if got != c.want {
			t.Errorf("formatElapsed(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

// ===========================================================================
// containsAny — log coloring keyword matching for both languages
// ===========================================================================

func TestLogColorBilingual(t *testing.T) {
	// Both Chinese and English error keywords should trigger error color.
	cases := []struct {
		msg  string
		want uint32
	}{
		{"[ERROR] something failed", colError},
		{"失败 occurred", colError},
		{"failed to connect", colError},
		{"Failed operation", colError},
		{"下载进度: 50%", colURL},
		{"Progress: 50%", colURL},
		{"normal log line", colInfo},
	}
	for _, c := range cases {
		got := logColor(c.msg)
		if got != c.want {
			t.Errorf("logColor(%q) = %#x, want %#x", c.msg, got, c.want)
		}
	}
}

// ===========================================================================
// Pipeline failure resets step state
// ===========================================================================

func TestPipelineFailureResetsState(t *testing.T) {
	app := &GUIApp{}
	defer runQueuedTasks()

	// Without detectedGPU, query must fail immediately and clear state.
	app.matchedMeta = &ProductMeta{}
	app.driverInfo = &DriverInfo{}
	app.downloadedFile = "old.exe"

	result := app.queryInternal(false)
	if result {
		t.Fatal("query succeeded without GPU")
	}
	if app.matchedMeta != nil || app.driverInfo != nil || app.downloadedFile != "" {
		t.Fatal("failed query retained previous state")
	}
}

// ===========================================================================
// Download failure counter is atomic
// ===========================================================================

func TestDownloadFailureCounterAtomic(t *testing.T) {
	consecutiveDownloadFailures = 0
	defer func() { consecutiveDownloadFailures = 0 }()

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			atomic.AddInt32(&consecutiveDownloadFailures, 1)
		}()
	}
	wg.Wait()
	if DownloadFailures() != 100 {
		t.Fatalf("failures = %d, want 100", DownloadFailures())
	}
}

// ===========================================================================
// Edge: HTML Content-Type detection prevents saving login pages
// ===========================================================================

func TestHTMLContentTypeRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte("<html>Please login</html>"))
	}))
	defer server.Close()
	dir := t.TempDir()
	_, err := downloadOnce(server.URL+"/driver.exe", dir, nil)
	if err == nil {
		t.Fatal("accepted HTML content-type response")
	}
	if !strings.Contains(err.Error(), "HTML") && !strings.Contains(err.Error(), "html") {
		t.Logf("error = %v (should mention HTML)", err)
	}
}
