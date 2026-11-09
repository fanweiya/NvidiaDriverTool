package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestI18nKeysComplete 检查代码里用到的每个 T("key") 都在中英两套文案中存在。
func TestI18nKeysComplete(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("列出源文件失败: %v", err)
	}
	keyPattern := regexp.MustCompile(`T\("([a-z_0-9]+)"\)`)
	used := map[string]string{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", name, err)
		}
		for _, m := range keyPattern.FindAllStringSubmatch(string(data), -1) {
			used[m[1]] = name
		}
	}
	if len(used) == 0 {
		t.Fatal("没有扫描到任何文案键")
	}
	for key, file := range used {
		if _, ok := zhStrings[key]; !ok {
			t.Fatalf("%s 使用的文案键 %q 在中文表中缺失", file, key)
		}
		if _, ok := enStrings[key]; !ok {
			t.Fatalf("%s 使用的文案键 %q 在英文表中缺失", file, key)
		}
	}
}
