package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// drained writes through fresh child pipes, then collects what the queue
// kept, without a disk writer running in between (a stalled disk).
func drained(t *testing.T, children ...func(w func(string))) string {
	t.Helper()
	log, err := newDaemonLogCapture()
	if err != nil {
		t.Fatal(err)
	}
	for _, child := range children {
		out, err := log.childOutput()
		if err != nil {
			t.Fatal(err)
		}
		child(func(s string) {
			if _, err := out.WriteString(s); err != nil {
				t.Fatal(err)
			}
		})
		out.Close()
	}
	log.output.Close()
	log.drains.Wait()
	log.queue.close()
	var buf bytes.Buffer
	log.collect(&buf)
	return buf.String()
}

func TestDaemonLogKeepsFailureLinesWhenTheQueueOverflows(t *testing.T) {
	pad := strings.Repeat("x", 180)
	got := drained(t, func(w func(string)) {
		for i := range 200 {
			w(fmt.Sprintf("2027-01-01T09:00:00.000Z DETAIL db.query n=%d %s\n", i, pad))
		}
		for i := range 3000 {
			w(fmt.Sprintf("2027/01/01 09:00:00 ordinary %d %s\n", i, pad))
		}
		for i := range 50 {
			w(fmt.Sprintf("2027-01-01T09:00:01.000Z ERROR request op=demo.fail code=internal ref=7K3M-Q9TD n=%d\n", i))
		}
		w("2027-01-01T09:00:02.000Z WARN request op=demo.slow\n")
	})
	if !strings.HasSuffix(got, "\n") || !strings.Contains(got, "DAEMON_LOG_DROPPED bytes=") {
		t.Fatalf("no drop report: %q", got[max(0, len(got)-200):])
	}
	for i := range 50 {
		if !strings.Contains(got, fmt.Sprintf("code=internal ref=7K3M-Q9TD n=%d\n", i)) {
			t.Fatalf("failure line %d lost", i)
		}
	}
	if !strings.Contains(got, "WARN request op=demo.slow\n") || strings.Contains(got, "DETAIL") {
		t.Fatal("detail kept or a slow line lost")
	}
	for _, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		if strings.Contains(line, "ordinary") && !strings.HasSuffix(line, pad) {
			t.Fatalf("fragment: %q", line)
		}
	}
}

func TestDaemonLogEndsTheLineARestartedChildLeftOpen(t *testing.T) {
	got := drained(t,
		func(w func(string)) { w("first child line\n"); w("crashed mid-li") },
		func(w func(string)) { w("second child line\n") },
		func(w func(string)) { w(strings.Repeat("y", 3*logBlockSize) + "\nafter long\n") },
	)
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	want := map[string]bool{"first child line": true, "crashed mid-li": true, "second child line": true, "after long": true}
	long := 0
	for _, line := range lines {
		switch {
		case want[line]:
			delete(want, line)
		case strings.HasPrefix(line, "yyyy") && len(line) == logBlockSize-1:
			long++
		case strings.HasPrefix(line, "DAEMON_LOG_DROPPED"):
		default:
			t.Fatalf("spliced or cut line %q", line[:min(len(line), 60)])
		}
	}
	if len(want) != 0 || long != 1 {
		t.Fatalf("missing %v, long lines %d", want, long)
	}
}
