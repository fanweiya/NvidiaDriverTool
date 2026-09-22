package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadURLFileNames(t *testing.T) {
	for _, raw := range []string{
		"https://example.com/597.06-driver.exe?token=abc",
		edgeMirrorProxy + "https://example.com/597.06-driver.exe?token=abc",
	} {
		if got := resolveFileName(raw, nil); got != "597.06-driver.exe" {
			t.Fatalf("filename = %q", got)
		}
	}
	resp := &http.Response{Header: http.Header{"Content-Disposition": {`attachment; filename="driver.exe"; size=10`}}}
	if got := resolveFileName("https://example.com/", resp); got != "driver.exe" {
		t.Fatalf("header filename = %q", got)
	}
	if got := resolveFileName("", nil); got != "nvidia-driver.exe" {
		t.Fatalf("fallback filename = %q", got)
	}
}

func TestDownloadCreatesDirectoryAndRetainsPartialFiles(t *testing.T) {
	for _, truncated := range []bool{false, true} {
		t.Run(map[bool]string{false: "complete", true: "truncated"}[truncated], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if truncated {
					w.Header().Set("Content-Length", "100")
				}
				w.Write([]byte("MZtest payload"))
			}))
			defer server.Close()
			dir := filepath.Join(t.TempDir(), "Downloads")
			completed := false
			path, err := downloadOnce(server.URL+"/driver.exe?token=abc", dir, func(pct int, _, _, _ float64) { completed = pct == 100 })
			if truncated {
				if err == nil || completed {
					t.Fatal("truncated download reported success")
				}
				if _, err := os.Stat(filepath.Join(dir, "driver.exe")); !os.IsNotExist(err) {
					t.Fatalf("partial download became an installer: %v", err)
				}
			} else {
				if err != nil || !completed {
					t.Fatalf("download failed: %v", err)
				}
				data, err := os.ReadFile(path)
				if err != nil || string(data) != "MZtest payload" {
					t.Fatalf("unexpected downloaded data: %q, %v", data, err)
				}
			}
			_, statErr := os.Stat(filepath.Join(dir, "driver.exe.downloading"))
			if (truncated && statErr != nil) || (!truncated && !os.IsNotExist(statErr)) {
				t.Fatalf("incorrect partial file state: %v", statErr)
			}
		})
	}
}

func TestParseNvidiaSmiMultipleGPUs(t *testing.T) {
	info := parseNvidiaSmiOutput("NVIDIA RTX PRO 4000 Blackwell, 597.06\r\nNVIDIA GeForce RTX 4090, 597.06\r\n")
	if info.Name != "NVIDIA RTX PRO 4000 Blackwell" || info.DriverVersion != "597.06" {
		t.Fatalf("mixed GPU rows: %+v", info)
	}
}
