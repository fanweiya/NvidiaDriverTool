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

// downloadState 是单项下载的显式状态机：idle -> running <-> paused -> aborted。
// 取消贯穿整项下载：Abort 取消 control 自带的 context，之后绑定的每次尝试
// 都从它派生，检查后、绑定前发生的取消也不会漏掉。零值可用，context 惰性创建。
type downloadState int

const (
	downloadIdle downloadState = iota
	downloadRunning
	downloadPaused
	downloadAborted
)

type DownloadControl struct {
	mu     sync.Mutex
	resume chan struct{}
	state  downloadState
	ctx    context.Context
	cancel context.CancelFunc
}

func NewDownloadControl() *DownloadControl {
	return &DownloadControl{}
}

// Context 返回整项下载的 context，Abort 后立即取消；已取消时返回已取消的 context。
func (c *DownloadControl) Context() context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx == nil {
		c.ctx, c.cancel = context.WithCancel(context.Background())
		if c.state == downloadAborted {
			c.cancel()
		}
	}
	return c.ctx
}

// Pause 只接受尚未暂停且尚未取消的下载。
func (c *DownloadControl) Pause() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == downloadPaused || c.state == downloadAborted {
		return false
	}
	c.state = downloadPaused
	c.resume = make(chan struct{})
	return true
}

// Resume clears the pause flag and wakes the download loop.
func (c *DownloadControl) Resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == downloadPaused {
		c.state = downloadRunning
		close(c.resume)
		c.resume = nil
	}
}

// PauseRequested reports whether a pause is pending without blocking.
func (c *DownloadControl) PauseRequested() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state == downloadPaused
}

// WaitForResume blocks until the download is resumed or aborted.
func (c *DownloadControl) WaitForResume() {
	for {
		c.mu.Lock()
		resume := c.resume
		c.mu.Unlock()
		if resume == nil {
			return
		}
		<-resume
	}
}

// Abort 终止下载：取消整项 context 并唤醒暂停中的读取操作。幂等。
func (c *DownloadControl) Abort() {
	c.mu.Lock()
	if c.state == downloadAborted {
		c.mu.Unlock()
		return
	}
	wasPaused := c.state == downloadPaused
	c.state = downloadAborted
	cancel := c.cancel
	if wasPaused {
		close(c.resume)
		c.resume = nil
	}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Aborted reports whether Abort() has been called.
func (c *DownloadControl) Aborted() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state == downloadAborted
}

// DownloadDriverWithControl downloads using a caller-provided pause control.
func DownloadDriverWithControl(address, targetDir string, progress ProgressCallback, log NetworkLog, control *DownloadControl) (string, error) {
	if control == nil {
		return "", errors.New("missing download control: use NewDownloadControl()")
	}
	if control.Aborted() {
		return "", context.Canceled
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("driver URL requires an HTTP or HTTPS address with a host")
	}
	if strings.TrimSpace(targetDir) == "" {
		return "", errors.New("driver download directory is empty")
	}
	client := newNvidiaClient(0)
	defer client.CloseIdleConnections()
	wait := func(delay time.Duration) {
		ctx, cancel := context.WithTimeout(control.Context(), delay)
		defer cancel()
		<-ctx.Done()
	}
	path, err := downloadSources(client, officialDownloadSources(address), targetDir, progress, log, wait, 45*time.Second, control)
	if err == nil {
		atomic.StoreInt32(&consecutiveDownloadFailures, 0)
	} else if !errors.Is(err, context.Canceled) {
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
	if len(sources) == 0 {
		return "", errors.New("no driver download sources")
	}
	if client == nil || control == nil || sleep == nil || idle <= 0 {
		return "", errors.New("driver download requires a client, control, retry delay handler and positive idle timeout")
	}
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
			if control.Aborted() {
				return "", context.Canceled
			}
			if log != nil {
				log(fmt.Sprintf(T("network_attempt"), host, attempt+1, networkAttempts))
			}
			path, err := downloadAttempt(client, source, dir, progress, log, idle, control)
			if err == nil {
				return path, nil
			}
			if control.Aborted() || errors.Is(err, context.Canceled) {
				return "", context.Canceled
			}
			err = fmt.Errorf("download host=%s attempt=%d: %w", host, attempt+1, err)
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
					failures = append(failures, err)
					break
				}
			}
			delay, retry := retryDelay(err, attempt)
			if !retry || attempt == networkAttempts-1 {
				failures = append(failures, err)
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
	ctx, cancel := context.WithCancel(control.Context())
	defer cancel()
	// 绑定后复查：取消若发生在尝试检查之后、绑定之前，派生 context 已取消，
	// 这里直接返回，不再发出请求。
	if control.Aborted() {
		return "", context.Canceled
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
	if control.Aborted() {
		return "", context.Canceled
	}
	if ctx.Err() != nil {
		err = fmt.Errorf("no download data for %s: %w", idle, io.ErrUnexpectedEOF)
	} else if err == nil && total >= 0 && downloaded != total {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		return "", fmt.Errorf("transfer file=%q received=%d expected=%d: %w", partial, downloaded, total, err)
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	if err := validateDriverFile(partial); err != nil {
		os.Remove(partial)
		os.Remove(partial + ".json")
		return "", err
	}
	if control.Aborted() {
		return "", context.Canceled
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
	start, offset := lastTime, downloaded
	timer.Stop()
	for {
		if control.PauseRequested() {
			control.WaitForResume()
			lastTime, lastBytes = time.Now(), downloaded
			start, offset = lastTime, downloaded
		}
		if control.Aborted() {
			return downloaded, context.Canceled
		}
		// 只计算网络读取耗时，暂停、写入、进度回调和主动限速不占用超时时间。
		timer.Reset(idle)
		n, readErr := body.Read(buf)
		timer.Stop()
		if n > 0 {
			waitDownloadLimit(start, downloaded-offset+int64(n), control)
		}
		if control.Aborted() {
			return downloaded, context.Canceled
		}
		if n > 0 {
			written, err := out.Write(buf[:n])
			downloaded += int64(written)
			if err != nil {
				return downloaded, err
			}
			if written != n {
				return downloaded, io.ErrShortWrite
			}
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

func waitDownloadLimit(start time.Time, received int64, control *DownloadControl) {
	for {
		limit := downloadSpeedLimitKB.Load()
		if limit <= 0 || control.Aborted() || control.PauseRequested() {
			return
		}
		expected := time.Duration(float64(received) / (float64(limit) * 1024) * float64(time.Second))
		wait := expected - time.Since(start)
		if wait <= 0 {
			return
		}
		time.Sleep(min(wait, 100*time.Millisecond))
	}
}
