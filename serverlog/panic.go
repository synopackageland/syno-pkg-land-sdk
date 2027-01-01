package serverlog

import (
	"errors"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// PanicError turns a recovered panic into an error for the failure line:
// cause "panic" and at= the file and line that panicked. The panic value is
// never kept. Call it directly in the deferred function that recovered.
func PanicError(recovered any) error {
	_ = recovered
	return &panicError{at: panicAt()}
}

type panicError struct{ at string }

func (e *panicError) Error() string { return "panic" }

// AtOf returns where err's panic happened (base file name and line, such as
// "files.go:118"), or "".
func AtOf(err error) string {
	var p *panicError
	if errors.As(err, &p) {
		return p.at
	}
	return ""
}

// panicAt finds the first frame below runtime.gopanic that is not in the
// runtime: the code that panicked.
func panicAt() string {
	pcs := make([]uintptr, 32)
	n := runtime.Callers(3, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	below := false
	for {
		f, more := frames.Next()
		if below && !strings.HasPrefix(f.Function, "runtime.") {
			at := filepath.Base(f.File) + ":" + strconv.Itoa(f.Line)
			if Token(at) {
				return at
			}
			return ""
		}
		if f.Function == "runtime.gopanic" {
			below = true
		}
		if !more {
			return ""
		}
	}
}
