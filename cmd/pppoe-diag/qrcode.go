package main

import (
	"fmt"
	"io"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// wifiPayload builds the standard Wi-Fi join payload (WIFI:T:WPA;S:<ssid>;P:<passphrase>;;).
func wifiPayload(ssid, passphrase string) string {
	return "WIFI:T:WPA;S:" + escapeWifi(ssid) + ";P:" + escapeWifi(passphrase) + ";;"
}

func escapeWifi(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '\\', ';', ',', ':', '"':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// printJoinQRCode writes a Wi-Fi join QR code to the console so the phone can
// scan it instead of typing the random SSID and passphrase.
// Source: github.com/skip2/go-qrcode (MIT).
func printJoinQRCode(w io.Writer, ssid, passphrase string) {
	code, err := qrcode.New(wifiPayload(ssid, passphrase), qrcode.Medium)
	if err != nil || code == nil {
		return
	}
	code.DisableBorder = true
	bitmap := code.Bitmap()
	if len(bitmap) == 0 {
		return
	}
	width := len(bitmap[0])
	for _, row := range bitmap {
		if len(row) != width {
			return
		}
	}
	const quiet = 4
	colored := enableANSIColor()
	blank := strings.Repeat("  ", width+2*quiet)
	fmt.Fprintln(w, "Scan with the phone camera to join the hotspot:")
	for i := 0; i < quiet; i++ {
		if colored {
			fmt.Fprintln(w, "\x1b[30;47m"+blank+"\x1b[0m")
		} else {
			fmt.Fprintln(w)
		}
	}
	for _, row := range bitmap {
		var b strings.Builder
		b.WriteString(strings.Repeat("  ", quiet))
		for _, dark := range row {
			if dark {
				b.WriteString("██")
			} else {
				b.WriteString("  ")
			}
		}
		b.WriteString(strings.Repeat("  ", quiet))
		if colored {
			fmt.Fprintln(w, "\x1b[30;47m"+b.String()+"\x1b[0m")
		} else {
			fmt.Fprintln(w, b.String())
		}
	}
	for i := 0; i < quiet; i++ {
		if colored {
			fmt.Fprintln(w, "\x1b[30;47m"+blank+"\x1b[0m")
		} else {
			fmt.Fprintln(w)
		}
	}
}
