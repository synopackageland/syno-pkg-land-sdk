//go:build !linux

package background

func openSpoolWatcher(string) spoolWatcher { return nil }
