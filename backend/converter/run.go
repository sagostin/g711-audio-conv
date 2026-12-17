package converter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"time"
)

// slots caps how many ffmpeg processes run at once across the whole server,
// so a burst of uploads (or one large ZIP) can't oversubscribe the CPU.
// Configure with MAX_CONCURRENT_JOBS (default: number of CPUs).
var slots = make(chan struct{}, maxConcurrent())

// ffmpegTimeout bounds a single ffmpeg invocation. Configure with
// FFMPEG_TIMEOUT_SEC (default: 300).
var ffmpegTimeout = time.Duration(envInt("FFMPEG_TIMEOUT_SEC", 300)) * time.Second

func maxConcurrent() int {
	n := envInt("MAX_CONCURRENT_JOBS", runtime.NumCPU())
	if n < 1 {
		n = 1
	}
	return n
}

func envInt(key string, fallback int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return fallback
}

// runFFmpeg runs ffmpeg with the given args once a slot is free. It is
// cancelled when ctx is done (e.g. the client disconnects) or the timeout hits.
func runFFmpeg(ctx context.Context, args ...string) ([]byte, error) {
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	ctx, cancel := context.WithTimeout(ctx, ffmpegTimeout)
	defer cancel()

	full := append([]string{"-hide_banner", "-nostdin"}, args...)
	out, err := exec.CommandContext(ctx, "ffmpeg", full...).CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("ffmpeg timed out after %s", ffmpegTimeout)
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	return out, err
}
