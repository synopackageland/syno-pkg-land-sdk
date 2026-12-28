//go:build !linux

package main

import "time"

func newLifecycleWake(dirs []string, interval time.Duration) lifecycleWake {
	return pollWake{interval, time.After}
}
