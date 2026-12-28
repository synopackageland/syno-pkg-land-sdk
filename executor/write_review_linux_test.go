//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestReviewCanceledWriteDoesNotLeavePartialDestination(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires disposable local Linux root runner")
	}
	base, err := os.MkdirTemp("/tmp", "p2review-write-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	if err := os.Chmod(base, 0711); err != nil {
		t.Fatal(err)
	}
	stage, dest := filepath.Join(base, "stage"), filepath.Join(base, "dest")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	s := Subject{UID: 1200, GID: 100, Groups: []int{100}}
	if err := os.Chown(dest, s.UID, s.GID); err != nil {
		t.Fatal(err)
	}
	const prefix = "partial"
	if err := os.WriteFile(filepath.Join(stage, "source"), []byte(prefix+" remainder"), 0600); err != nil {
		t.Fatal(err)
	}

	// Write validates the regular staged file. The launcher gives the real copy
	// child a FIFO on FD 3 so it can write the prefix but cannot finish the copy
	// before we cancel. Opening read/write keeps the FIFO from reaching EOF.
	fifo := filepath.Join(base, "copy-input")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	input, err := os.OpenFile(fifo, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if _, err := input.WriteString(prefix); err != nil {
		t.Fatal(err)
	}

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(base, "child")
	errorLog := filepath.Join(base, "error")
	body := "#!/bin/sh\nexport W3_MOVE_CHILD=\"$1\"\n" +
		"if [ \"$1\" = move-child ]; then exec 3<" + strconv.Quote(fifo) + "; fi\n" +
		"exec " + strconv.Quote(binary) + " -test.run=^TestMoveChild$ 2>" + strconv.Quote(errorLog) + "\n"
	if err := os.WriteFile(launcher, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var writeErr error
	w := subprocessWriter{Staging: stage, Executable: launcher, PackageUID: 0}
	go func() {
		defer close(done)
		_, writeErr = w.Write(context.WithValue(ctx, writeJobKey{}, "job1"), s, "source", dest, "file", dest)
	}()
	defer func() {
		cancel()
		<-done
	}()

	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	deadline := time.NewTimer(10 * time.Second)
	defer deadline.Stop()
waitForPrefix:
	for {
		select {
		case <-done:
			b, _ := os.ReadFile(errorLog)
			t.Fatalf("child ended before write: %v %s", writeErr, b)
		case <-deadline.C:
			t.Fatal("child did not write the prefix")
		case <-tick.C:
			entries, err := os.ReadDir(dest)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if !validTemporary(entry.Name()) {
					t.Fatalf("unexpected destination entry during copy: %s", entry.Name())
				}
				info, err := entry.Info()
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				if info.Size() == int64(len(prefix)) {
					break waitForPrefix
				}
			}
		}
	}
	cancel()
	<-done
	if writeErr == nil {
		t.Fatal("expected cancellation")
	}
	entries, err := os.ReadDir(dest)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("canceled write left destination entries", entries)
	}
}
