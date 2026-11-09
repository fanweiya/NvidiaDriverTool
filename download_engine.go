package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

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

// DownloadControl pauses, resumes, and aborts an in-flight download.
// Progress and resume state are untouched by pause/resume, so a paused
// download continues where it stopped.
type DownloadControl struct {
	mu      sync.Mutex
	cond    *sync.Cond
	paused  bool
	aborted bool   // set by Abort(); checked by retry loops to bail out
	abortFn func() // cancels the HTTP transport, aborting all in-flight requests
}

func NewDownloadControl() *DownloadControl {
	c := &DownloadControl{}
	c.cond = sync.NewCond(&c.mu)
	return c
}

// Pause returns whether pausing was accepted (false if already paused).
func (c *DownloadControl) Pause() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused {
		return false
	}
	c.paused = true
	return true
}

// Resume clears the pause flag and wakes the download loop.
func (c *DownloadControl) Resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.paused = false
	c.cond.Broadcast()
}

// PauseRequested reports whether a pause is pending without blocking.
func (c *DownloadControl) PauseRequested() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused
}

// WaitForResume blocks until the download is resumed.
func (c *DownloadControl) WaitForResume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.paused {
		c.cond.Wait()
	}
}

// SetAbortFunc stores a function that aborts the download by closing
// the underlying HTTP transport connections. Called by the GUI when
// the user confirms window close during an active download.
func (c *DownloadControl) SetAbortFunc(fn func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.abortFn = fn
}

// Abort cancels the download by tearing down the HTTP transport.
// Safe to call from any goroutine; does nothing if no abort func is set.
func (c *DownloadControl) Abort() {
	c.mu.Lock()
	c.aborted = true
	fn := c.abortFn
	c.mu.Unlock()
	if fn != nil {
		fn()
	}
	// Wake up the download loop if it's paused so it can exit.
	c.mu.Lock()
	c.paused = false
	c.cond.Broadcast()
	c.mu.Unlock()
}

// Aborted reports whether Abort() has been called.
func (c *DownloadControl) Aborted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.aborted
}

func DownloadDriverWithLog(address, targetDir string, progress ProgressCallback, log NetworkLog) (string, error) {
	return DownloadDriverWithControl(address, targetDir, progress, log, NewDownloadControl())
}

// DownloadDriverWithControl downloads using a caller-provided pause control.
func DownloadDriverWithControl(address, targetDir string, progress ProgressCallback, log NetworkLog, control *DownloadControl) (string, error) {
	client := newNvidiaClient(0)
	defer client.CloseIdleConnections()
	// Wire up abort so the GUI can cancel this download on window close.
	control.SetAbortFunc(func() { client.CloseIdleConnections() })
	defer control.SetAbortFunc(nil)
	path, err := downloadSources(client, officialDownloadSources(address), targetDir, progress, log, time.Sleep, 45*time.Second, control)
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

// sourceHost extracts the host component from an address URL.
func sourceHost(address string) string {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		return u.Host
	}
	return address
}

func downloadSources(client *http.Client, sources []string, dir string, progress ProgressCallback, log NetworkLog, sleep func(time.Duration), idle time.Duration, control *DownloadControl) (string, error) {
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
	rateLimitedHosts := make(map[string]bool)
	for _, source := range sources {
		host := sourceHost(source)
		if rateLimitedHosts[host] {
			continue
		}
		for attempt := 0; attempt < networkAttempts; attempt++ {
			if control != nil && control.Aborted() {
				return "", fmt.Errorf("download aborted")
			}
			if log != nil {
				log(fmt.Sprintf(T("network_attempt"), source, attempt+1, networkAttempts))
			}
			path, err := downloadAttempt(client, source, dir, progress, log, idle, control)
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
					rateLimitedHosts[host] = true
					failures = append(failures, fmt.Errorf("%s: %w", source, err))
					break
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
			if control != nil && control.Aborted() {
				return "", fmt.Errorf("download aborted")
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
	return downloadAttempt(client, address, dir, progress, nil, 45*time.Second, NewDownloadControl())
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

func downloadAttempt(client *http.Client, address, dir string, progress ProgressCallback, log NetworkLog, idle time.Duration, control *DownloadControl) (string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	final := filepath.Join(dir, resolveFileName(address, nil))
	partial := final + ".downloading"
	state, offset := loadResume(partial, address)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Wire context cancellation into the control so Abort() can cancel
	// this in-flight HTTP request immediately, not just idle connections.
	if control != nil {
		control.SetAbortFunc(func() {
			cancel()
			client.CloseIdleConnections()
		})
	}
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
	resp.Body = &rateLimitedBody{r: resp.Body}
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
	downloaded, err := copyDriverBody(out, resp.Body, offset, total, progress, timer, idle, control)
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

func copyDriverBody(out io.Writer, body io.Reader, downloaded, total int64, progress ProgressCallback, timer *time.Timer, idle time.Duration, control *DownloadControl) (int64, error) {
	buf := make([]byte, 128*1024)
	lastTime, lastBytes := time.Now(), downloaded
	for {
		// Pausing parks the read loop with the stall timer stopped, so the idle
		// window is not consumed while the user has it paused.
		if control != nil && control.PauseRequested() {
			timer.Stop()
			control.WaitForResume()
			lastTime, lastBytes = time.Now(), downloaded
			timer.Reset(idle)
		}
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

// computeFileSHA256 computes the hexadecimal SHA-256 hash of a file.
func computeFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// downloadSpeedLimitKB 是当前的下载限速（KB/s），0 表示不限速；改动立即对进行中的下载生效。
var downloadSpeedLimitKB atomic.Int64

// rateLimitedBody 按每秒字节数限制读取速度，用于下载限速。
type rateLimitedBody struct {
	r     io.ReadCloser
	start time.Time
	read  int64
}

func (b *rateLimitedBody) Read(p []byte) (int, error) {
	if b.start.IsZero() {
		b.start = time.Now()
	}
	n, err := b.r.Read(p)
	b.read += int64(n)
	if limit := downloadSpeedLimitKB.Load(); limit > 0 && n > 0 {
		perSecond := limit * 1024
		expected := time.Duration(float64(b.read) / float64(perSecond) * float64(time.Second))
		if wait := expected - time.Since(b.start); wait > 0 {
			time.Sleep(wait)
		}
	}
	return n, err
}

func (b *rateLimitedBody) Close() error { return b.r.Close() }
