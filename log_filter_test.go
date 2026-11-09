package main

import "testing"

// TestFilteredLogsByLevelAndQuery 验证日志的级别过滤与关键字搜索。
func TestFilteredLogsByLevelAndQuery(t *testing.T) {
	app := &GUIApp{}
	app.logLines = []logLine{
		{text: "[INFO] detect ok", level: 0},
		{text: "[WARN] slow network", level: 1},
		{text: "[ERROR] download failed", level: 2},
	}

	if got := len(app.filteredLogs()); got != 3 {
		t.Fatalf("no filter: got %d lines, want 3", got)
	}

	app.logLevel = 1
	if got := len(app.filteredLogs()); got != 2 {
		t.Fatalf("warnings and errors: got %d lines, want 2", got)
	}

	app.logLevel = 2
	if got := len(app.filteredLogs()); got != 1 {
		t.Fatalf("errors only: got %d lines, want 1", got)
	}

	app.logLevel = 0
	app.logSearch = "NETWORK"
	if got := len(app.filteredLogs()); got != 1 {
		t.Fatalf("search is case-insensitive: got %d lines, want 1", got)
	}

	app.logSearch = "nothing-matches"
	if got := len(app.filteredLogs()); got != 0 {
		t.Fatalf("no match: got %d lines, want 0", got)
	}
}

// TestErrorLogSetsBanner 验证错误级日志会填充错误提示条。
func TestErrorLogSetsBanner(t *testing.T) {
	app := &GUIApp{}
	app.appendLog("[ERROR] boom")
	runQueuedTasks()
	if app.lastError == "" {
		t.Fatal("error log did not set the error banner text")
	}
	app.dismissError()
	runQueuedTasks()
	if app.lastError != "" {
		t.Fatalf("dismissError left %q", app.lastError)
	}
}
