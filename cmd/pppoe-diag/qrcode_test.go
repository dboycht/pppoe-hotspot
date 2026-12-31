package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestWifiPayloadEscapesSpecials(t *testing.T) {
	if got, want := wifiPayload("PPPoE-1234abcd", "0123456789abcdef"),
		"WIFI:T:WPA;S:PPPoE-1234abcd;P:0123456789abcdef;;"; got != want {
		t.Fatalf("payload = %q, want %q", got, want)
	}
	if got, want := wifiPayload(`a;b,c:d"e\f`, `p;a:s\s`),
		`WIFI:T:WPA;S:a\;b\,c\:d\"e\\f;P:p\;a\:s\\s;;`; got != want {
		t.Fatalf("escaped payload = %q, want %q", got, want)
	}
}

func TestPrintJoinQRCode(t *testing.T) {
	var out bytes.Buffer
	printJoinQRCode(&out, "PPPoE-1234abcd", "0123456789abcdef")
	text := out.String()
	if !strings.Contains(text, "Scan with the phone camera to join the hotspot:") {
		t.Fatal("QR prompt missing")
	}
	if !strings.Contains(text, "██") {
		t.Fatal("QR modules missing")
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) < 30 {
		t.Fatalf("QR has only %d lines", len(lines))
	}
}
