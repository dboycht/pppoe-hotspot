//go:build !windows

package main

func desktopAdministrator() bool { return false }

// enableANSIColor reports whether ANSI colors can be used for the console QR code.
func enableANSIColor() bool {
	return true
}
