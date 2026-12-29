//go:build !windows

package main

func collect() (inventory, error) {
	return inventory{}, errWindowsRequired
}
