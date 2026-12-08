package xlogger

import "testing"

// TestFirstCallerEmpty checks that an empty or over-deep stack reports no
// caller instead of a fabricated ":0" location.
func TestFirstCallerEmpty(t *testing.T) {
	if got := firstCaller(nil); got != "" {
		t.Fatalf("firstCaller(nil) = %q, want empty", got)
	}
}
