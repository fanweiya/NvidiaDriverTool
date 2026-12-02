package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func copyCleanupExecutable(t *testing.T, path string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	destination, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(destination, source)
	closeErr := destination.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		t.Fatal(err)
	}
}

func cleanupTestDirectory(t *testing.T) string {
	t.Helper()
	if err := os.MkdirAll(".verification", 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(".verification", "update-cleanup-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func TestUpdateCleanupWaitsForWindowsFileRelease(t *testing.T) {
	dir := cleanupTestDirectory(t)
	old := filepath.Join(dir, ".NvidiaDriverTool.exe.old-"+strconv.Itoa(os.Getpid()))
	copyCleanupExecutable(t, old)
	path, err := syscall.UTF16PtrFromString(old)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(path, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if handle != syscall.InvalidHandle {
			if err := syscall.CloseHandle(handle); err != nil {
				t.Error(err)
			}
		}
	}()
	completed := make(chan error, 1)
	go func() { completed <- cleanupUpdateFiles(dir, "NvidiaDriverTool.exe", 3*time.Second) }()
	select {
	case err := <-completed:
		t.Fatalf("文件仍被占用时清理已经结束: %v", err)
	case <-time.After(350 * time.Millisecond):
	}
	if err := syscall.CloseHandle(handle); err != nil {
		t.Fatal(err)
	}
	handle = syscall.InvalidHandle
	if err := <-completed; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("旧文件没有删除: %v", err)
	}
}

func TestUpdateCleanupPreservesUnrelatedFiles(t *testing.T) {
	dir := cleanupTestDirectory(t)
	for _, name := range []string{".unrelated.exe.old-123", ".NvidiaDriverTool.exe.old-0", ".NvidiaDriverTool.exe.old-01", ".NvidiaDriverTool.exe.old-text", "icon.ico", ".mygo-files"} {
		path := filepath.Join(dir, name)
		copyCleanupExecutable(t, path)
		defer func() {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("应当保留文件 %s: %v", name, err)
			}
		}()
	}
	directory := filepath.Join(dir, ".icon.ico.old-123")
	if err := os.Mkdir(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cleanupUpdateFiles(dir, "NvidiaDriverTool.exe", time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(directory); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateCleanupReportsWindowsFileTimeout(t *testing.T) {
	path := filepath.Join(cleanupTestDirectory(t), ".icon.ico.old-123")
	copyCleanupExecutable(t, path)
	widePath, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(widePath, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(handle)
	if err := removeUpdateFile(path, 40*time.Millisecond); err == nil {
		t.Fatal("文件持续占用时必须返回错误")
	}
}
