package main

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestInstallerElevationFallback(t *testing.T) {
	for _, tc := range []struct {
		name          string
		startErr      error
		elevationErr  error
		wantElevation bool
		wantErr       error
	}{
		{name: "normal launch"},
		{name: "elevation required", startErr: &os.PathError{Op: "fork/exec", Path: `C:\Driver package\setup.exe`, Err: syscall.Errno(740)}, wantElevation: true},
		{name: "missing file", startErr: syscall.Errno(2), wantErr: syscall.Errno(2)},
		{name: "access denied", startErr: syscall.Errno(5), wantErr: syscall.Errno(5)},
		{name: "consent cancelled", startErr: syscall.Errno(740), elevationErr: syscall.Errno(1223), wantElevation: true, wantErr: syscall.Errno(1223)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			starts, elevations := 0, 0
			_, err := startInstallerWithElevation(
				func() (int, error) { starts++; return 0, tc.startErr },
				func() (int, error) { elevations++; return 0, tc.elevationErr },
			)
			if starts != 1 || (elevations == 1) != tc.wantElevation || elevations > 1 {
				t.Fatalf("unexpected launch attempts: start=%d elevation=%d", starts, elevations)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
