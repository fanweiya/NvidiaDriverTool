package main

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestProbeCommandTerminatesOnDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := runProbeCommand(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "Start-Sleep -Seconds 60")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected probe deadline, got %v", err)
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("probe did not return promptly: %v", elapsed)
	}

	nextCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	out, err := runProbeCommand(nextCtx, "cmd.exe", "/D", "/C", "echo next-probe-completed")
	if err != nil || strings.TrimSpace(out) != "next-probe-completed" {
		t.Fatalf("later probe could not run after timeout: output=%q error=%v", out, err)
	}
}

func TestProbeCommandReportsProcessFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := runProbeCommand(ctx, "cmd.exe", "/D", "/C", "exit 7"); err == nil {
		t.Fatal("failed probe was reported as successful")
	}
}

func TestProbeCommandRejectsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runProbeCommand(ctx, "cmd.exe", "/D", "/C", "echo unexpected"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
