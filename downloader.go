package main

import (
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// defaultDownloadDir returns the user's Downloads directory with robust fallbacks
// to os.UserHomeDir() and os.TempDir() to prevent path degradation when
// USERPROFILE is unset in non-interactive/system service sessions.
func defaultDownloadDir() string {
	if configured := loadSettings().DownloadDir; configured != "" {
		return configured
	}
	if profile := os.Getenv("USERPROFILE"); profile != "" {
		return filepath.Join(profile, "Downloads")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Downloads")
	}
	return filepath.Join(os.TempDir(), "Downloads")
}

// resolveFileName picks a sensible local file name, preferring the URL path
// and falling back to any Content-Disposition header.
func resolveFileName(downloadURL string, resp *http.Response) string {
	if parsed, err := url.Parse(downloadURL); err == nil && !strings.HasSuffix(parsed.Path, "/") {
		if base := safeDownloadName(parsed.Path); base != "" {
			return base
		}
	}
	if resp != nil {
		if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
			if base := safeDownloadName(params["filename"]); base != "" {
				return base
			}
		}
	}
	return "nvidia-driver.exe"
}

func safeDownloadName(name string) string {
	base := filepath.Base(name)
	if base == "" || base == "." || base == ".." || strings.ContainsAny(base, `<>:"/\|?*`+"\x00") {
		return ""
	}
	return base
}
