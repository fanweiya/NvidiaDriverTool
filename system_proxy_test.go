package main

import "testing"

// TestParseSystemProxy 覆盖注册表 ProxyServer 的两种写法。
func TestParseSystemProxy(t *testing.T) {
	cases := []struct {
		server string
		want   string
	}{
		{"127.0.0.1:7897", "http://127.0.0.1:7897"},
		{"http=127.0.0.1:7897;https=127.0.0.1:7897", "http://127.0.0.1:7897"},
		// Windows 的 "https=" 指被代理的协议，代理本身仍是 HTTP 代理
		{"https=proxy.corp:8443", "http://proxy.corp:8443"},
		{"", ""},
		{"ftp=1.2.3.4:21", ""},
		{"http=not a url", ""},
	}
	for _, c := range cases {
		got := ""
		if u := parseSystemProxy(c.server); u != nil {
			got = u.String()
		}
		if got != c.want {
			t.Fatalf("parseSystemProxy(%q) = %q, 期望 %q", c.server, got, c.want)
		}
	}
}
