package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func noRetrySleep(time.Duration) {}

func TestInterruptedDownloadsResumeSafely(t *testing.T) {
	payload := "MZ" + strings.Repeat("driver data", 100)
	for _, mode := range []string{"resume", "ignore-range", "changed-file", "wrong-range", "range-expired"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				call := calls.Add(1)
				if r.Header.Get("Referer") != nvidiaManualPage || r.Header.Get("Accept-Encoding") != "identity" {
					t.Error("missing normal download headers")
				}
				w.Header().Set("ETag", `"driver-v1"`)
				w.Header().Set("Content-Type", "application/octet-stream")
				if call == 1 {
					w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
					w.Write([]byte(payload[:20]))
					return
				}
				if call == 2 {
					if r.Header.Get("Range") != "bytes=20-" || r.Header.Get("If-Range") != `"driver-v1"` {
						t.Errorf("incorrect resume: %v", r.Header)
					}
					switch mode {
					case "resume":
						w.Header().Set("Content-Range", fmt.Sprintf("bytes 20-%d/%d", len(payload)-1, len(payload)))
						w.Header().Set("Content-Length", fmt.Sprint(len(payload)-20))
						w.WriteHeader(206)
						w.Write([]byte(payload[20:]))
						return
					case "changed-file":
						w.Header().Set("ETag", `"driver-v2"`)
					case "wrong-range":
						w.Header().Set("Content-Range", fmt.Sprintf("bytes 10-%d/%d", len(payload)-1, len(payload)))
						w.WriteHeader(206)
						w.Write([]byte(payload[10:]))
						return
					case "range-expired":
						w.WriteHeader(416)
						return
					}
				}
				if call == 3 && r.Header.Get("Range") != "" {
					t.Error("bad range was reused")
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
				w.Write([]byte(payload))
			}))
			defer server.Close()
			dir := t.TempDir()
			file, err := downloadSources(server.Client(), []string{server.URL + "/driver.exe"}, dir, nil, nil, noRetrySleep, time.Second, NewDownloadControl())
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(file)
			if err != nil || string(data) != payload {
				t.Fatalf("corrupt final file: %v", err)
			}
			if _, err := os.Stat(file + ".downloading.json"); !os.IsNotExist(err) {
				t.Fatal("resume metadata was not removed")
			}
		})
	}
}

func TestStalledDownloadRecovers(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "10")
		w.Header().Set("ETag", `"v1"`)
		if calls.Add(1) == 1 {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.Write([]byte("MZ12345678"))
	}))
	defer server.Close()
	if _, err := downloadSources(server.Client(), []string{server.URL + "/driver.exe"}, t.TempDir(), nil, nil, noRetrySleep, 100*time.Millisecond, NewDownloadControl()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("requests=%d", calls.Load())
	}
}

func TestRateLimitAndOfficialNodeFallback(t *testing.T) {
	var calls atomic.Int32
	limited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(429)
			return
		}
		w.WriteHeader(404)
	}))
	defer limited.Close()
	working := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("MZdriver")) }))
	defer working.Close()
	var delays []time.Duration
	_, err := downloadSources(limited.Client(), []string{limited.URL + "/driver.exe", working.URL + "/driver.exe"}, t.TempDir(), nil, nil, func(d time.Duration) { delays = append(delays, d) }, time.Second, NewDownloadControl())
	if err != nil {
		t.Fatal(err)
	}
	if len(delays) != 1 || delays[0] != 2*time.Second || calls.Load() != 2 {
		t.Fatalf("delays=%v calls=%d", delays, calls.Load())
	}
	sources := officialDownloadSources("https://us.download.nvidia.com/Windows/test.exe")
	if len(sources) != 3 || !strings.HasPrefix(sources[0], "https://cn.download.nvidia.com/") {
		t.Fatalf("sources=%v", sources)
	}
	for _, source := range sources {
		if strings.Contains(source, "workers.dev") {
			t.Fatal("unexpected third-party relay")
		}
	}
}

func TestRestartedDownloadUsesSavedProgress(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Length", "10")
		if calls.Add(1) == 1 {
			w.Write([]byte("MZ123"))
			return
		}
		if r.Header.Get("Range") != "bytes=5-" {
			t.Errorf("missing saved range: %v", r.Header)
		}
		w.Header().Set("Content-Length", "5")
		w.Header().Set("Content-Range", "bytes 5-9/10")
		w.WriteHeader(206)
		w.Write([]byte("45678"))
	}))
	defer server.Close()
	dir := t.TempDir()
	if _, err := downloadOnce(server.URL+"/driver.exe", dir, nil); err == nil {
		t.Fatal("expected disconnect")
	}
	file, err := downloadOnce(server.URL+"/driver.exe", dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	if string(data) != "MZ12345678" {
		t.Fatalf("file=%q", data)
	}
}

func TestSavedMirrorIsTriedBeforeDefaultNode(t *testing.T) {
	var calls atomic.Int32
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Length", "10")
			w.Write([]byte("MZ123"))
			return
		}
		if r.Header.Get("Range") != "bytes=5-" {
			t.Error("mirror progress was discarded")
		}
		w.Header().Set("Content-Length", "5")
		w.Header().Set("Content-Range", "bytes 5-9/10")
		w.WriteHeader(206)
		w.Write([]byte("45678"))
	}))
	defer mirror.Close()
	unavailable := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("default node was tried before saved mirror")
		w.WriteHeader(503)
	}))
	defer unavailable.Close()
	dir := t.TempDir()
	if _, err := downloadOnce(mirror.URL+"/driver.exe", dir, nil); err == nil {
		t.Fatal("expected interruption")
	}
	_, err := downloadSources(mirror.Client(), []string{unavailable.URL + "/driver.exe", mirror.URL + "/driver.exe"}, dir, nil, nil, noRetrySleep, time.Second, NewDownloadControl())
	if err != nil {
		t.Fatal(err)
	}
}

func TestQueryTimeoutRecovers(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			<-r.Context().Done()
			return
		}
		w.Write([]byte(`{"Success":"1"}`))
	}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 100 * time.Millisecond
	if _, err := fetchJSON(client, server.URL); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestErrorPagesNeverBecomeInstallers(t *testing.T) {
	for _, contentType := range []string{"text/html", "application/octet-stream"} {
		t.Run(contentType, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", contentType)
				w.Write([]byte("<html>login required</html>"))
			}))
			defer server.Close()
			dir := t.TempDir()
			if _, err := downloadOnce(server.URL+"/driver.exe", dir, nil); err == nil {
				t.Fatal("accepted HTML installer")
			}
			if _, err := os.Stat(filepath.Join(dir, "driver.exe")); !os.IsNotExist(err) {
				t.Fatal("error page saved as exe")
			}
		})
	}
}

func TestQueryRetriesTemporaryFailure(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "https://www.nvidia.com" || r.Header.Get("Referer") == "" {
			t.Error("missing query headers")
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		w.Write([]byte(`{"Success":"1"}`))
	}))
	defer server.Close()
	if _, err := fetchJSON(server.Client(), server.URL); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestLongRetryAfterDoesNotHammerService(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
	}))
	defer server.Close()
	_, err := downloadSources(server.Client(), []string{server.URL, server.URL}, t.TempDir(), nil, nil, func(time.Duration) { t.Fatal("must return long cooldown to caller") }, time.Second, NewDownloadControl())
	if err == nil || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
}

func TestLongRetryAfterFallbackToDifferentHost(t *testing.T) {
	var limitedCalls atomic.Int32
	limited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limitedCalls.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(429)
	}))
	defer limited.Close()

	working := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("MZdriver"))
	}))
	defer working.Close()

	destDir := t.TempDir()
	path, err := downloadSources(limited.Client(), []string{limited.URL + "/driver.exe", working.URL + "/driver.exe"}, destDir, nil, nil, func(time.Duration) { t.Fatal("must not sleep for long Retry-After") }, time.Second, NewDownloadControl())
	if err != nil {
		t.Fatalf("expected fallback to succeed, got: %v", err)
	}
	if limitedCalls.Load() != 1 {
		t.Fatalf("expected 1 limited request, got: %d", limitedCalls.Load())
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "MZdriver" {
		t.Fatalf("unexpected downloaded content: %q, err: %v", data, err)
	}
}

func TestLiveOfficialDownload(t *testing.T) {
	dir := os.Getenv("NVIDIA_LIVE_DOWNLOAD_DIR")
	if dir == "" {
		t.Skip("set NVIDIA_LIVE_DOWNLOAD_DIR to test a full official download")
	}
	products, err := FetchMetadataWithLog(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"RTX 4090", "NVIDIA RTX PRO 4000 Blackwell"} {
		meta, err := MatchGPU(name, products)
		if err != nil {
			t.Fatal(err)
		}
		driver, err := QueryDriverWithLog(meta, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: %s %s", name, driver.Name, driver.Version)
		if name == "RTX 4090" {
			continue
		}
		last := -1
		path, err := DownloadDriverWithControl(driver.DownloadURL, dir, func(pct int, speed, current, total float64) {
			if pct/10 != last || pct == 100 {
				last = pct / 10
				t.Logf("%d%% %.1f/%.1f MB %.1f MB/s", pct, current, total, speed)
			}
		}, func(message string) { t.Log(message) }, NewDownloadControl())
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("Downloaded: %s", path)
	}
}
