package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDownloadAbortBeforeRegistration(t *testing.T) {
	control := NewDownloadControl()
	control.Abort()
	ctx, cancel := context.WithCancel(control.Context())
	defer cancel()
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("取消请求早于 HTTP 注册时，没有取消请求上下文")
	}
	if control.Pause() {
		t.Fatal("已取消的下载仍然接受暂停请求")
	}
}

func TestDownloadAbortRegistrationRace(t *testing.T) {
	for range 1000 {
		control := NewDownloadControl()
		var ctx context.Context
		var cancel context.CancelFunc
		var group sync.WaitGroup
		group.Add(2)
		go func() { defer group.Done(); control.Abort() }()
		go func() { defer group.Done(); ctx, cancel = context.WithCancel(control.Context()) }()
		group.Wait()
		if !errors.Is(ctx.Err(), context.Canceled) {
			cancel()
			t.Fatal("并发取消与 HTTP 注册丢失了取消请求")
		}
		cancel()
	}
}

func TestCancelledCopyDoesNotWriteExecutable(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		t.Fatal(err)
	}
	output, err := os.Create(filepath.Join(t.TempDir(), "driver.exe.downloading"))
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	control := NewDownloadControl()
	control.Abort()
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	copied, err := copyDriverBody(output, input, 0, info.Size(), nil, timer, time.Minute, control)
	if !errors.Is(err, context.Canceled) || copied != 0 {
		t.Fatalf("已取消的下载仍复制了程序: bytes=%d error=%v", copied, err)
	}
	info, err = output.Stat()
	if err != nil || info.Size() != 0 {
		t.Fatalf("已取消的下载修改了文件: info=%v error=%v", info, err)
	}
}

func TestEmptySourcesCannotReportSuccess(t *testing.T) {
	path, err := downloadSources(http.DefaultClient, nil, t.TempDir(), nil, nil, time.Sleep, time.Second, NewDownloadControl())
	if err == nil || path != "" {
		t.Fatalf("空下载来源报告成功: path=%q error=%v", path, err)
	}
}

func TestDownloadInvalidRequestHasNoSideEffects(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "download")
	var control DownloadControl
	if !control.Pause() {
		t.Fatal("初始下载无法暂停")
	}
	control.Abort()
	before := DownloadFailures()
	if _, err := DownloadDriverWithControl(nvidiaManualPage, dir, nil, nil, &control); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消错误=%v", err)
	}
	if _, err := DownloadDriverWithControl(nvidiaManualPage, dir, nil, nil, nil); err == nil {
		t.Fatal("缺失控制器仍然开始下载")
	}
	if _, err := DownloadDriverWithControl("", dir, nil, nil, NewDownloadControl()); err == nil {
		t.Fatal("缺失地址仍然开始下载")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) || DownloadFailures() != before {
		t.Fatalf("无效请求创建了文件或影响故障计数: %v %d", err, DownloadFailures())
	}
}

// 通过本机 HTTP 传输当前测试程序。传输途中关闭第一条 TCP 连接，校验续传文件。
func TestDownloadInterruptedTCPResumesExecutable(t *testing.T) {
	src, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	active := make(chan net.Conn, 1)
	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, src)
		}),
		ConnState: func(c net.Conn, state http.ConnState) {
			if state == http.StateNew {
				active <- c
			}
		},
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	defer func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	}()
	client := newNvidiaClientWithProxy(15*time.Second, "direct", "")
	defer client.CloseIdleConnections()
	address := "http://" + listener.Addr().String() + "/" + filepath.Base(src)
	dir := t.TempDir()
	previous := downloadSpeedLimitKB.Swap(128)
	defer downloadSpeedLimitKB.Store(previous)
	var closed bool
	interrupt := func(_ int, _, _, _ float64) {
		if !closed {
			closed = true
			downloadSpeedLimitKB.Store(0)
			if err := (<-active).Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, err = downloadAttempt(client, address, dir, interrupt, nil, 500*time.Millisecond, NewDownloadControl())
	if !closed || err == nil || !strings.Contains(err.Error(), "received=") || strings.Contains(err.Error(), "no download data") {
		t.Fatalf("网络中断的诊断信息不完整或限速导致超时: %v", err)
	}
	final := filepath.Join(dir, filepath.Base(src))
	if _, err := os.Stat(final); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("中断后出现完整文件: %v", err)
	}
	if _, n := loadResume(final+".downloading", address); n == 0 {
		t.Fatal("中断时未保留续传位置")
	}
	var resumed bool
	path, err := downloadAttempt(client, address, dir, nil, func(string) { resumed = true }, time.Second*5, NewDownloadControl())
	if err != nil || !resumed {
		t.Fatalf("未使用已保存的续传位置: %v", err)
	}
	want, err := computeFileSHA256(src)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := computeFileSHA256(path); err != nil || got != want {
		t.Fatalf("续传文件 SHA256=%s 原文件=%s 错误=%v", got, want, err)
	}
}
