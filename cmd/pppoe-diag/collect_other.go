//go:build !windows

package main

import "github.com/dboycht/pppoe-hotspot/internal/diagnostic"

func collect() (inventory, error) {
	return inventory{}, diagnostic.ErrWindowsRequired
}
