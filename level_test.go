package xlogger_test

import (
	"testing"

	"github.com/go-comm/xlogger"
)

func TestParseLevel(t *testing.T) {
	cases := []struct {
		in   string
		want xlogger.Level
	}{
		{"trace", xlogger.TraceLevel},
		{"DEBUG", xlogger.DebugLevel},
		{" Info ", xlogger.InfoLevel},
		{"warning", xlogger.WarnLevel},
		{"error", xlogger.ErrorLevel},
		{"FATAL", xlogger.FatalLevel},
		{"bogus", xlogger.InfoLevel},
		{"", xlogger.InfoLevel},
	}
	for _, tc := range cases {
		if got := xlogger.ParseLevel(tc.in); got != tc.want {
			t.Errorf("ParseLevel(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if got := xlogger.ParseLevel("bogus", xlogger.WarnLevel); got != xlogger.WarnLevel {
		t.Errorf("ParseLevel with default = %v, want %v", got, xlogger.WarnLevel)
	}
}

func TestLevelString(t *testing.T) {
	if got := xlogger.WarnLevel.String(); got != "WARN" {
		t.Errorf("WarnLevel.String() = %q, want WARN", got)
	}
	if got := xlogger.Level(99).String(); got != "UNKNOWN" {
		t.Errorf("unknown level = %q, want UNKNOWN", got)
	}
}

// TestZeroValueLoggerUsesTrace checks the documented zero-value level: only a
// Logger built by New starts at InfoLevel.
func TestZeroValueLoggerUsesTrace(t *testing.T) {
	var logger xlogger.Logger
	if got := logger.Level(); got != xlogger.TraceLevel {
		t.Fatalf("zero Logger level = %v, want %v", got, xlogger.TraceLevel)
	}
	if logger.Adapter() == nil {
		t.Fatal("zero Logger has no default adapter")
	}
}

func TestLevelFiltering(t *testing.T) {
	a := &captureAdapter{}
	logger := xlogger.New(a, xlogger.WithLevel(xlogger.WarnLevel))

	logger.Infof("hidden")
	logger.Warnf("shown %d", 1)

	entries := a.snapshot()
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].level != xlogger.WarnLevel {
		t.Fatalf("level = %v, want WARN", entries[0].level)
	}
	if entries[0].msg != "shown 1\n" {
		t.Fatalf("msg = %q, want %q", entries[0].msg, "shown 1\n")
	}
}

func TestPrintfHonorsLevel(t *testing.T) {
	a := &captureAdapter{}
	logger := xlogger.New(a, xlogger.WithLevel(xlogger.ErrorLevel))
	logger.Printf("hidden")
	logger.Print("hidden")
	if entries := a.snapshot(); len(entries) != 0 {
		t.Fatalf("entries = %d, want 0", len(entries))
	}
}

func TestFilteredLogSkipsFormatting(t *testing.T) {
	var called bool
	logger := xlogger.New(xlogger.DiscardAdapter{}, xlogger.WithLevel(xlogger.ErrorLevel))

	logger.Debugf("%s", recordingStringer{&called})
	logger.Debug(recordingStringer{&called})
	if called {
		t.Fatal("filtered log was formatted")
	}

	logger.Errorf("%s", recordingStringer{&called})
	if !called {
		t.Fatal("enabled log was not formatted")
	}
}

type recordingStringer struct{ called *bool }

func (r recordingStringer) String() string {
	*r.called = true
	return "formatted"
}
