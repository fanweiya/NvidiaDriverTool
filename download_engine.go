package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// Recognize legacy URLs, but download only through official NVIDIA nodes.
const edgeMirrorProxy = "https://edgemirror.fanweiya.workers.dev/proxy/"
const nvidiaManualPage = "https://www.nvidia.com/en-us/drivers/"
const maxConsecutiveFailures = 3

var consecutiveDownloadFailures int32

type ProgressCallback func(percent int, speedMB float64, currentMB float64, totalMB float64)
type NetworkLog func(string)

type resumeInfo struct {
	URL       string
	Validator string
	Total     int64
}

func DownloadDriver(address, targetDir string, progress ProgressCallback) (string, error) {
	return DownloadDriverWithLog(address, targetDir, progress, nil)
}

func DownloadDriverWithLog(address, targetDir string, progress ProgressCallback, log NetworkLog) (string, error) {
	client := newNvidiaClient(0)
	defer client.CloseIdleConnections()
	path, err := downloadSources(client, officialDownloadSources(address), targetDir, progress, log, time.Sleep, 45*time.Second)
	if err == nil {
		atomic.StoreInt32(&consecutiveDownloadFailures, 0)
	} else {
		atomic.AddInt32(&consecutiveDownloadFailures, 1)
	}
	return path, err
}

func officialDownloadSources(address string) []string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" {
		return []string{address}
	}
	switch u.Host {
	case "us.download.nvidia.com", "cn.download.nvidia.com", "international.download.nvidia.com":
		var sources []string
		for _, host := range []string{"cn.download.nvidia.com", u.Host, "us.download.nvidia.com", "international.download.nvidia.com"} {
			v := *u
			v.Host = host
			duplicate := false
			for _, existing := range sources {
				if existing == v.String() {
					duplicate = true
				}
			}
			if !duplicate {
				sources = append(sources, v.String())
			}
		}
		return sources
	}
	return []string{address}
}

func downloadSources(client *http.Client, sources []string, dir string, progress ProgressCallback, log NetworkLog, sleep func(time.Duration), idle time.Duration) (string, error) {
	// Prefer the node that owns a resumable file from the previous run.
	sources = append([]string(nil), sources...)
	for i, source := range sources {
		partial := filepath.Join(dir, resolveFileName(source, nil)) + ".downloading"
		if _, offset := loadResume(partial, source); offset > 0 {
			sources[0], sources[i] = sources[i], sources[0]
			break
		}
	}
	var failures []error
	for _, source := range sources {
		for attempt := 0; attempt < networkAttempts; attempt++ {
			if log != nil {
				log(fmt.Sprintf(T("network_attempt"), source, attempt+1, networkAttempts))
			}
			path, err := downloadAttempt(client, source, dir, progress, log, idle)
			if err == nil {
				return path, nil
			}
			if log != nil {
				log(fmt.Sprintf("[WARN] %v", err))
			}
			var disk *os.PathError
			if errors.As(err, &disk) {
				return "", err
			}
			var status *httpFailure
			if errors.As(err, &status) {
				if status.wait > 30*time.Second || (attempt == networkAttempts-1 && (status.wait > 0 || status.status == 429)) {
					return "", err
				}
			}
			delay, retry := retryDelay(err, attempt)
			if !retry || attempt == networkAttempts-1 {
				failures = append(failures, fmt.Errorf("%s: %w", source, err))
				break
			}
			if log != nil {
				log(fmt.Sprintf(T("network_retry"), delay))
			}
			sleep(delay)
		}
	}
	return "", errors.Join(failures...)
}

func DownloadFailures() int         { return int(atomic.LoadInt32(&consecutiveDownloadFailures)) }
func ShouldSuggestManualPage() bool { return DownloadFailures() >= maxConsecutiveFailures }

func downloadOnce(address, dir string, progress ProgressCallback) (string, error) {
	client := newNvidiaClient(0)
	defer client.CloseIdleConnections()
	return downloadAttempt(client, address, dir, progress, nil, 45*time.Second)
}

func loadResume(path, address string) (resumeInfo, int64) {
	var state resumeInfo
	data, err := os.ReadFile(path + ".json")
	if err != nil || json.Unmarshal(data, &state) != nil || state.URL != address || state.Validator == "" {
		return resumeInfo{}, 0
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() <= 0 || (state.Total > 0 && info.Size() >= state.Total) {
		return resumeInfo{}, 0
	}
	return state, info.Size()
}

func downloadAttempt(client *http.Client, address, dir string, progress ProgressCallback, log NetworkLog, idle time.Duration) (string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	final := filepath.Join(dir, resolveFileName(address, nil))
	partial := final + ".downloading"
	state, offset := loadResume(partial, address)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return "", err
	}
	setNvidiaHeaders(req, "application/octet-stream, */*")
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		req.Header.Set("If-Range", state.Validator)
		if log != nil {
			log(fmt.Sprintf(T("network_resume"), float64(offset)/(1024*1024)))
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		os.Remove(partial + ".json")
		return "", fmt.Errorf("resume range expired; restarting: %w", io.ErrUnexpectedEOF)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return "", responseFailure(resp)
	}
	total := resp.ContentLength
	if resp.StatusCode == http.StatusPartialContent {
		var start, end int64
		_, err := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total)
		if err != nil || offset == 0 || start != offset || end < start || total <= end ||
			(state.Total > 0 && total != state.Total) || (resp.ContentLength >= 0 && resp.ContentLength != end-start+1) || responseValidator(resp) != state.Validator {
			os.Remove(partial + ".json")
			return "", fmt.Errorf("invalid resume response; restarting: %w", io.ErrUnexpectedEOF)
		}
	} else {
		offset = 0
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return "", fmt.Errorf("server returned an HTML login/error page instead of a driver")
	}
	flags := os.O_CREATE | os.O_WRONLY
	if offset == 0 {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_APPEND
	}
	out, err := os.OpenFile(partial, flags, 0644)
	if err != nil {
		return "", err
	}
	defer out.Close()
	state = resumeInfo{URL: address, Validator: responseValidator(resp), Total: total}
	data, _ := json.Marshal(state)
	if err := os.WriteFile(partial+".json", data, 0644); err != nil {
		return "", err
	}

	// Abort a stalled body without imposing a time limit on a healthy slow download.
	timer := time.AfterFunc(idle, cancel)
	defer timer.Stop()
	downloaded, err := copyDriverBody(out, resp.Body, offset, total, progress, timer, idle)
	if ctx.Err() != nil {
		return "", fmt.Errorf("no download data for %s: %w", idle, io.ErrUnexpectedEOF)
	}
	if err != nil {
		return "", err
	}
	if total >= 0 && downloaded != total {
		return "", io.ErrUnexpectedEOF
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	if err := validateDriverFile(partial); err != nil {
		os.Remove(partial)
		os.Remove(partial + ".json")
		return "", err
	}
	if err := os.Rename(partial, final); err != nil {
		return "", err
	}
	os.Remove(partial + ".json")
	if progress != nil {
		progress(100, 0, float64(downloaded)/(1024*1024), float64(downloaded)/(1024*1024))
	}
	return final, nil
}

func responseValidator(resp *http.Response) string {
	if etag := resp.Header.Get("ETag"); strings.HasPrefix(etag, `"`) {
		return etag
	}
	if modified := resp.Header.Get("Last-Modified"); modified != "" {
		if _, err := http.ParseTime(modified); err == nil {
			return modified
		}
	}
	return ""
}

func copyDriverBody(out io.Writer, body io.Reader, downloaded, total int64, progress ProgressCallback, timer *time.Timer, idle time.Duration) (int64, error) {
	buf := make([]byte, 128*1024)
	lastTime, lastBytes := time.Now(), downloaded
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			timer.Reset(idle)
			written, err := out.Write(buf[:n])
			if err != nil {
				return downloaded, err
			}
			if written != n {
				return downloaded, io.ErrShortWrite
			}
			downloaded += int64(n)
			if elapsed := time.Since(lastTime).Seconds(); progress != nil && elapsed >= 0.3 {
				pct := 0
				if total > 0 {
					pct = int(float64(downloaded) * 100 / float64(total))
					if pct >= 100 {
						pct = 99
					}
				}
				progress(pct, float64(downloaded-lastBytes)/(1024*1024*elapsed), float64(downloaded)/(1024*1024), float64(max(total, 0))/(1024*1024))
				lastTime, lastBytes = time.Now(), downloaded
			}
		}
		if readErr == io.EOF {
			return downloaded, nil
		}
		if readErr != nil {
			return downloaded, readErr
		}
	}
}

func validateDriverFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != "MZ" {
		return fmt.Errorf("download is not a Windows executable; check for a network login or error page")
	}
	return nil
}
