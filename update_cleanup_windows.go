package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func startUpdateCleanup() {
	executable, err := os.Executable()
	if err != nil {
		panic(err)
	}
	go func() {
		if err := cleanupUpdateFiles(filepath.Dir(executable), filepath.Base(executable), 30*time.Second); err != nil {
			panic(err)
		}
	}()
}

func cleanupUpdateFiles(dir, executableName string, timeout time.Duration) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	owned := map[string]bool{
		strings.ToLower(executableName): true,
		"nvidiadrivertool.exe":          true,
		".mygo-files":                   true,
		"icon.ico":                      true,
		"icon.png":                      true,
	}
	for _, entry := range entries {
		name := entry.Name()
		separator := strings.LastIndex(name, ".old-")
		if !entry.Type().IsRegular() || !strings.HasPrefix(name, ".") || separator <= 1 {
			continue
		}
		if !owned[strings.ToLower(name[1:separator])] {
			continue
		}
		pidText := name[separator+len(".old-"):]
		pid, err := strconv.ParseUint(pidText, 10, 32)
		if err != nil || pid == 0 || strconv.FormatUint(pid, 10) != pidText {
			continue
		}
		if err := removeUpdateFile(filepath.Join(dir, name), timeout); err != nil {
			return fmt.Errorf("清理更新文件失败: %w", err)
		}
	}
	return nil
}

func removeUpdateFile(path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		err := os.Remove(path)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		// Windows 在旧进程退出及文件占用释放后允许删除。
		if !errors.Is(err, syscall.Errno(5)) && !errors.Is(err, syscall.Errno(32)) && !errors.Is(err, syscall.Errno(33)) {
			return err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return err
		}
		time.Sleep(min(200*time.Millisecond, remaining))
	}
}
