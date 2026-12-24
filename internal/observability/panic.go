package observability

import (
	"path/filepath"
	"runtime"
	"strconv"
)

// PanicPlace names the source line of the panic that a deferred function is
// handling, because its text could contain anything.
func PanicPlace() string {
	var callers [32]uintptr
	frames := runtime.CallersFrames(callers[:runtime.Callers(2, callers[:])])
	panicking := false
	for {
		frame, more := frames.Next()
		inRuntime := len(frame.Function) > 8 && frame.Function[:8] == "runtime."
		if panicking && !inRuntime {
			return filepath.Base(frame.File) + ":" + strconv.Itoa(frame.Line)
		}
		panicking = panicking || frame.Function == "runtime.gopanic"
		if !more {
			return "unknown"
		}
	}
}
