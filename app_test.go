package main

import (
	"testing"
)

func TestParseURIIntoProfile(t *testing.T) {
	testURI := "aetheria://testtoken@203.0.113.10:3478/?sni=google.com&insecure=1&obfs=webrtc&pinSHA256=abcdef&ech=AAj%2BDQAEAAAAAA%3D%3D#VPS%20Frankfurt%20%F0%9F%87%A9%F0%9F%87%AA"

	p, err := parseURIIntoProfile(testURI)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if p.Server != "203.0.113.10:3478" {
		t.Errorf("expected server 203.0.113.10:3478, got %s", p.Server)
	}
	if p.Auth != "testtoken" {
		t.Errorf("expected auth testtoken, got %s", p.Auth)
	}
	if p.SNI != "google.com" {
		t.Errorf("expected SNI google.com, got %s", p.SNI)
	}
	if !p.Insecure {
		t.Errorf("expected Insecure true, got false")
	}
	if p.Obfs != "webrtc" {
		t.Errorf("expected Obfs webrtc, got %s", p.Obfs)
	}
	if p.PinSHA256 != "abcdef" {
		t.Errorf("expected pinSHA256 abcdef, got %s", p.PinSHA256)
	}
	if p.ECH != "AAj+DQAEAAAAAA==" {
		t.Errorf("expected ECH AAj+DQAEAAAAAA==, got %s", p.ECH)
	}
	if p.Flag != "🇩🇪" {
		t.Errorf("expected flag 🇩🇪, got %s", p.Flag)
	}
}

func TestDetectFlag(t *testing.T) {
	cases := []struct {
		name string
		host string
		want string
	}{
		{"Hostkey Frankfurt", "78.17.74.42", "🇩🇪"},
		{"My HK Server", "1.2.3.4", "🇭🇰"},
		{"Shenzhen Edge", "5.6.7.8", "🇨🇳"},
		{"Tokyo Fast", "9.10.11.12", "🇯🇵"},
		{"Custom Node", "13.14.15.16", "⚡"},
	}

	for _, c := range cases {
		got := detectFlag(c.name, c.host)
		if got != c.want {
			t.Errorf("detectFlag(%q, %q) = %q, want %q", c.name, c.host, got, c.want)
		}
	}
}
