//go:build !windows

package main

import "errors"

func experimentBackend() (*experimentAdapter, error) {
	return nil, errors.New("Live WinRT experiments require Windows. Use --simulate for the offline controller.")
}
