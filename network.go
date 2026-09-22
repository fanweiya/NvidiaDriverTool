package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

const networkAttempts = 3

func newNvidiaClient(timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: transport, Timeout: timeout}
}

func setNvidiaHeaders(req *http.Request, accept string) {
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36")
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Referer", nvidiaManualPage)
}

type httpFailure struct {
	status int
	wait   time.Duration
}

func (e *httpFailure) Error() string {
	return fmt.Sprintf("HTTP %d %s (Retry-After: %s)", e.status, http.StatusText(e.status), e.wait)
}

func responseFailure(resp *http.Response) error {
	delay := time.Duration(0)
	value := resp.Header.Get("Retry-After")
	if seconds, err := strconv.ParseInt(value, 10, 32); err == nil && seconds > 0 {
		delay = time.Duration(seconds) * time.Second
	} else if date, err := http.ParseTime(value); err == nil {
		delay = time.Until(date)
	}
	return &httpFailure{status: resp.StatusCode, wait: delay}
}

func retryDelay(err error, attempt int) (time.Duration, bool) {
	var status *httpFailure
	if errors.As(err, &status) {
		if status.wait > 30*time.Second {
			return 0, false
		}
		if status.status != 408 && status.status != 429 && status.status < 500 {
			return 0, false
		}
		if status.wait > 0 {
			return status.wait, true
		}
	}
	var network net.Error
	if status != nil || errors.As(err, &network) || errors.Is(err, io.ErrUnexpectedEOF) {
		return time.Duration(1<<attempt) * time.Second, true
	}
	return 0, false
}

func fetchJSON(client *http.Client, address string, logs ...NetworkLog) ([]byte, error) {
	var log NetworkLog
	if len(logs) > 0 {
		log = logs[0]
	}
	var last error
	for attempt := 0; attempt < networkAttempts; attempt++ {
		if log != nil {
			log(fmt.Sprintf(T("network_query"), attempt+1, networkAttempts))
		}
		body, err := fetchJSONOnce(client, address)
		if err == nil {
			return body, nil
		}
		last = err
		if log != nil {
			log(fmt.Sprintf("[WARN] %v", err))
		}
		delay, retry := retryDelay(err, attempt)
		if !retry || attempt == networkAttempts-1 {
			break
		}
		if log != nil {
			log(fmt.Sprintf(T("network_retry"), delay))
		}
		time.Sleep(delay)
	}
	return nil, last
}

func fetchJSONOnce(client *http.Client, address string) ([]byte, error) {
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return nil, err
	}
	setNvidiaHeaders(req, "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("Origin", "https://www.nvidia.com")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, responseFailure(resp)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if !json.Valid(body) {
		return nil, fmt.Errorf("NVIDIA service returned invalid JSON (possibly a network login or error page)")
	}
	return body, nil
}
