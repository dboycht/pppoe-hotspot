//go:build !windows

package main

// enableANSIColor reports whether ANSI colors can be used for the console QR code.
func enableANSIColor() bool {
	return true
}
