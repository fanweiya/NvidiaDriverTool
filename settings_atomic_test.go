package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomicKeepsValidSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := writeFileAtomic(path, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(path, []byte(`{broken`)); err == nil {
		t.Fatal("无效 JSON 不应写入")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != `{"a":1}` {
		t.Fatalf("正式件应保持上一有效版本: %s %v", data, err)
	}
}
