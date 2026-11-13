package netutil

import "testing"

func TestIsLoopbackHost(t *testing.T) {
	cases := map[string]bool{
		"localhost":     true,
		"LocalHost":     true,
		"127.0.0.1":     true,
		"127.1.2.3":     true,
		"::1":           true,
		"[::1]":         true,
		"":              false,
		"evil.example":  false,
		"localhost.com": false,
		"10.0.0.1":      false,
		"0.0.0.0":       false,
		"::":            false,
		"128.0.0.1":     false,
	}
	for host, want := range cases {
		if got := IsLoopbackHost(host); got != want {
			t.Errorf("IsLoopbackHost(%q) = %v, хотим %v", host, got, want)
		}
	}
}

func TestIsLoopbackAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:18081": true,
		"localhost:18081": true,
		"[::1]:18081":     true,
		"127.0.0.5:1":     true,
		":18081":          false,
		"0.0.0.0:18081":   false,
		"10.0.0.1:18081":  false,
		"127.0.0.1":       false,
		"evil.example:80": false,
	}
	for addr, want := range cases {
		if got := IsLoopbackAddr(addr); got != want {
			t.Errorf("IsLoopbackAddr(%q) = %v, хотим %v", addr, got, want)
		}
	}
}
