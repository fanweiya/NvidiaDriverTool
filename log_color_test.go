package main

import "testing"

// TestLogColorClassification 验证日志着色：型号里的 "RTX 4090" 不能被当成错误标记。
func TestLogColorClassification(t *testing.T) {
	cases := []struct {
		msg  string
		want uint32
	}{
		{"[MATCH] 成功匹配官方型号: GeForce RTX 40 Series | NVIDIA GeForce RTX 4090 | Windows 11", colOK},
		{"[OK] 最新官方驱动: v621.14", colOK},
		{"[ERROR] 下载失败: timeout", colError},
		{"[WARN] 代理不可用", colWarn},
		{"[URL] https://us.download.nvidia.com/Windows/621.14/driver.exe", colURL},
		{"[INFO] 官方产品数据库就绪", colInfo},
	}
	for _, c := range cases {
		if got := logColor(c.msg); got != c.want {
			t.Fatalf("logColor(%q) = %v, 期望 %v", c.msg, got, c.want)
		}
	}
}

// TestMatchLogDoesNotRaiseBanner 验证成功匹配的日志不会填充错误横幅。
func TestMatchLogDoesNotRaiseBanner(t *testing.T) {
	app := &GUIApp{}
	app.appendLog("[MATCH] 成功匹配官方型号: GeForce RTX 40 Series | NVIDIA GeForce RTX 4090 | Windows 11")
	runQueuedTasks()
	if app.lastError != "" {
		t.Fatalf("匹配成功不应触发错误横幅，实际为 %q", app.lastError)
	}
	app.appendLog("[ERROR] 下载失败")
	runQueuedTasks()
	if app.lastError == "" {
		t.Fatal("错误日志应当填充错误横幅")
	}
}
