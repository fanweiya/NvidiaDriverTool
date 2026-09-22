package main

import (
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
)

// resolveFileName picks a sensible local file name, preferring the original URL
// over the proxy wrapper and any Content-Disposition header
func resolveFileName(downloadURL string, resp *http.Response) string {
	// Strip proxy prefix so the real file name is used
	name := downloadURL
	if len(name) > len(edgeMirrorProxy) && name[:len(edgeMirrorProxy)] == edgeMirrorProxy {
		name = name[len(edgeMirrorProxy):]
	}
	if parsed, err := url.Parse(name); err == nil && !strings.HasSuffix(parsed.Path, "/") {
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
