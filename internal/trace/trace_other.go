//go:build !(linux && amd64)

package trace

import (
	"context"
	"errors"
	"runtime"
)

// ErrUnsupported is returned by Run when live syscall tracing is not available
// on this OS/architecture.
var ErrUnsupported = errors.New("live syscall tracing is not supported on this platform")

// Capabilities reports that live tracing is unavailable on this build.
func Capabilities() Capability {
	return Capability{
		Live:   false,
		Reason: "live syscall tracing currently requires linux/amd64; using static preview",
		OS:     runtime.GOOS,
		Arch:   runtime.GOARCH,
	}
}

// Run is unavailable on this platform.
func Run(_ context.Context, _ []string, _ Options) (*Result, error) {
	return nil, ErrUnsupported
}
