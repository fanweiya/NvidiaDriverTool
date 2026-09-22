package main

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// edgeMirrorProxy is the EdgeMirror universal proxy prefix used as a download fallback
const edgeMirrorProxy = "https://edgemirror.fanweiya.workers.dev/proxy/"

// nvidiaManualPage is the official NVIDIA driver lookup page shown as a manual fallback
const nvidiaManualPage = "https://www.nvidia.com/en-us/drivers/"

// maxConsecutiveFailures is the threshold before suggesting the manual download page
const maxConsecutiveFailures = 3

// consecutiveDownloadFailures tracks failures across attempts (GUI session lifetime)
var consecutiveDownloadFailures int32

// ProgressCallback signature for real-time download status updates
type ProgressCallback func(percent int, speedMB float64, currentMB float64, totalMB float64)

// DownloadDriver downloads the driver installer with progress reporting.
// It first tries a direct connection; on failure it retries through the EdgeMirror proxy.
// Returns the saved file path, or an error. Use DownloadFailures() to inspect the
// session failure counter for fallback hints.
func DownloadDriver(downloadURL string, targetDir string, onProgress ProgressCallback) (string, error) {
	// Attempt 1: direct
	path, err := downloadOnce(downloadURL, targetDir, onProgress)
	if err == nil {
		atomic.StoreInt32(&consecutiveDownloadFailures, 0)
		return path, nil
	}

	// Attempt 2: via EdgeMirror proxy
	path, err = downloadOnce(edgeMirrorProxy+downloadURL, targetDir, onProgress)
	if err == nil {
		atomic.StoreInt32(&consecutiveDownloadFailures, 0)
		return path, nil
	}

	atomic.AddInt32(&consecutiveDownloadFailures, 1)
	return "", err
}

// DownloadFailures returns the current consecutive download failure count
func DownloadFailures() int {
	return int(atomic.LoadInt32(&consecutiveDownloadFailures))
}

// ShouldSuggestManualPage reports whether the manual NVIDIA page hint should be shown
func ShouldSuggestManualPage() bool {
	return DownloadFailures() >= maxConsecutiveFailures
}

// downloadOnce performs a single download attempt from the given URL
func downloadOnce(downloadURL string, targetDir string, onProgress ProgressCallback) (string, error) {
	client := &http.Client{Timeout: 30 * time.Minute}
	req, err := http.NewRequest("GET", downloadURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to build request: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to initiate download: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("bad server response: %s", resp.Status)
	}

	fileName := resolveFileName(downloadURL, resp)
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create download directory: %w", err)
	}
	finalPath := filepath.Join(targetDir, fileName)
	tempPath := finalPath + ".downloading"

	out, err := os.Create(tempPath)
	if err != nil {
		return "", fmt.Errorf("failed to create destination file: %w", err)
	}
	defer func() {
		out.Close()
		os.Remove(tempPath)
	}()

	totalSize := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 128*1024) // 128KB buffer

	lastTime := time.Now()
	lastDownloaded := int64(0)
	var currentSpeed float64

	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			_, writeErr := out.Write(buf[:n])
			if writeErr != nil {
				return "", fmt.Errorf("error writing to disk: %w", writeErr)
			}
			downloaded += int64(n)

			now := time.Now()
			elapsed := now.Sub(lastTime).Seconds()
			if elapsed >= 0.3 {
				bytesDiff := downloaded - lastDownloaded
				currentSpeed = float64(bytesDiff) / (1024 * 1024 * elapsed)
				lastTime = now
				lastDownloaded = downloaded

				if onProgress != nil {
					pct := 0
					if totalSize > 0 {
						pct = int((float64(downloaded) / float64(totalSize)) * 100)
					}
					currMB := float64(downloaded) / (1024 * 1024)
					totMB := float64(totalSize) / (1024 * 1024)
					onProgress(pct, currentSpeed, currMB, totMB)
				}
			}
		}

		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("connection error during download: %w", err)
		}
	}

	if err := out.Close(); err != nil {
		return "", fmt.Errorf("failed to close downloaded file: %w", err)
	}
	if err := os.Rename(tempPath, finalPath); err != nil {
		return "", fmt.Errorf("failed to finalize downloaded file: %w", err)
	}

	if onProgress != nil {
		currMB := float64(downloaded) / (1024 * 1024)
		onProgress(100, 0, currMB, currMB)
	}

	return finalPath, nil
}

// resolveFileName picks a sensible local file name, preferring the original URL
// over the proxy wrapper and any Content-Disposition header
func resolveFileName(downloadURL string, resp *http.Response) string {
	// Strip proxy prefix so the real file name is used
	name := downloadURL
	if len(name) > len(edgeMirrorProxy) && name[:len(edgeMirrorProxy)] == edgeMirrorProxy {
		name = name[len(edgeMirrorProxy):]
	}
	if parsed, err := url.Parse(name); err == nil && !strings.HasSuffix(parsed.Path, "/") {
		if base := safeDownloadName(parsed.Path); base != "" {
			return base
		}
	}
	if resp != nil {
		if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
			if base := safeDownloadName(params["filename"]); base != "" {
				return base
			}
		}
	}
	return "nvidia-driver.exe"
}

func safeDownloadName(name string) string {
	base := filepath.Base(name)
	if base == "" || base == "." || base == ".." || strings.ContainsAny(base, `<>:"/\|?*`+"\x00") {
		return ""
	}
	return base
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func trimQuotes(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}
