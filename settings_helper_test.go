package main

import (
	"math"
	"testing"
)

// TestParseFileSize 验证把「1.04 GB」一类描述换算成字节数。
func TestParseFileSize(t *testing.T) {
	gbWanted := int64(math.Round(1.04 * float64(1<<30)))
	cases := []struct {
		in   string
		want int64
	}{
		{"1.04 GB", gbWanted},
		{"512 MB", 512 << 20},
		{"1,024 KB", 1024 << 10},
		{"2048 B", 2048},
		{"", 0},
		{"unknown", 0},
	}
	for _, c := range cases {
		got := parseFileSize(c.in)
		if math.Abs(float64(got-c.want)) > 2 {
			t.Fatalf("parseFileSize(%q) = %d, 期望 %d", c.in, got, c.want)
		}
	}
}

// TestProxyModeOf 验证代理模式的缺省推断。
func TestProxyModeOf(t *testing.T) {
	cases := []struct {
		name string
		s    AppSettings
		want string
	}{
		{"默认跟随系统", AppSettings{}, "system"},
		{"旧配置有地址视为手动", AppSettings{Proxy: "http://127.0.0.1:7890"}, "manual"},
		{"显式直连", AppSettings{ProxyMode: "direct", Proxy: "http://127.0.0.1:7890"}, "direct"},
		{"显式手动", AppSettings{ProxyMode: "manual"}, "manual"},
	}
	for _, c := range cases {
		if got := proxyModeOf(c.s); got != c.want {
			t.Fatalf("%s: proxyModeOf() = %q, 期望 %q", c.name, got, c.want)
		}
	}
}

// TestParseProxyURL 验证代理地址解析与校验。
func TestParseProxyURL(t *testing.T) {
	good := []string{"http://127.0.0.1:7890", "https://proxy.local:8080", "socks5://127.0.0.1:1080", "127.0.0.1:7890"}
	for _, s := range good {
		if _, err := parseProxyURL(s); err != nil {
			t.Fatalf("parseProxyURL(%q) 报错: %v", s, err)
		}
	}
	bad := []string{"", "ftp://127.0.0.1:21", "http://"}
	for _, s := range bad {
		if _, err := parseProxyURL(s); err == nil {
			t.Fatalf("parseProxyURL(%q) 应当报错", s)
		}
	}
}
