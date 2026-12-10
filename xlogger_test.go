package xlogger_test

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/go-comm/xlogger"
)

type captureEntry struct {
	level  xlogger.Level
	caller string
	msg    string
}

type captureAdapter struct {
	mu      sync.Mutex
	entries []captureEntry
}

func (a *captureAdapter) Output(level xlogger.Level, caller, msg string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	// An adapter owns framing; captureAdapter behaves like TextAdapter and
	// appends one newline without trimming msg.
	msg += "\n"
	a.entries = append(a.entries, captureEntry{level: level, caller: caller, msg: msg})
	return nil
}

func (a *captureAdapter) snapshot() []captureEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]captureEntry(nil), a.entries...)
}

func TestSetDefault(t *testing.T) {
	old := xlogger.Default()
	t.Cleanup(func() { xlogger.SetDefault(old) })

	a := &captureAdapter{}
	logger := xlogger.New(a, xlogger.WithLevel(xlogger.InfoLevel), xlogger.WithCaller(true))
	xlogger.SetDefault(logger)

	xlogger.Infof("via default %d", 1)
	entries := a.snapshot()
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].msg != "via default 1\n" {
		t.Fatalf("msg = %q", entries[0].msg)
	}
	if !strings.Contains(entries[0].caller, "xlogger_test.go:") {
		t.Fatalf("caller = %q, want xlogger_test.go", entries[0].caller)
	}

	xlogger.SetDefault(nil)
	if xlogger.Default() == nil {
		t.Fatal("SetDefault(nil) left Default() nil")
	}
}

func TestAdapterAppendsNewline(t *testing.T) {
	cases := []struct {
		name string
		emit func(*xlogger.Logger)
		want string
	}{
		{"Infof", func(l *xlogger.Logger) { l.Infof("a") }, "a\n"},
		{"Print", func(l *xlogger.Logger) { l.Print("b") }, "b\n"},
		{"Print trailing newline", func(l *xlogger.Logger) { l.Print("c\n") }, "c\n\n"},
		{"Error multiple newlines", func(l *xlogger.Logger) { l.Error("d\n\n") }, "d\n\n\n"},
		{"Print CRLF", func(l *xlogger.Logger) { l.Print("e\r\n") }, "e\r\n\n"},
		{"Print bare CR", func(l *xlogger.Logger) { l.Print("f\r") }, "f\r\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := &captureAdapter{}
			logger := xlogger.New(a)
			tc.emit(logger)
			entries := a.snapshot()
			if len(entries) != 1 {
				t.Fatalf("entries = %d, want 1", len(entries))
			}
			if msg := entries[0].msg; msg != tc.want {
				t.Fatalf("msg = %q, want %q", msg, tc.want)
			}
		})
	}
}

func TestCallerPointsAtUserCode(t *testing.T) {
	a := &captureAdapter{}
	logger := xlogger.New(a, xlogger.WithCaller(true))
	helperLog(logger)

	entries := a.snapshot()
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	caller := entries[0].caller
	if !strings.Contains(caller, "xlogger_test.go:") {
		t.Fatalf("caller = %q, want it to point at xlogger_test.go", caller)
	}
	if strings.Contains(caller, "logger.go") || strings.Contains(caller, "adapter.go") {
		t.Fatalf("caller = %q points inside xlogger", caller)
	}
}

func helperLog(l *xlogger.Logger) { l.Info("hi") }

func TestCallerDisabled(t *testing.T) {
	a := &captureAdapter{}
	logger := xlogger.New(a)
	logger.Info("hi")
	if got := a.snapshot()[0].caller; got != "" {
		t.Fatalf("caller = %q, want empty", got)
	}
}

// TestOutputAndOutputf checks that the exported low-level output entry points
// still filter by level, format correctly, and report the test code as the
// caller rather than something inside xlogger.
func TestOutputAndOutputf(t *testing.T) {
	a := &captureAdapter{}
	logger := xlogger.New(a, xlogger.WithLevel(xlogger.DebugLevel), xlogger.WithCaller(true))
	logger.Outputf(0, xlogger.InfoLevel, "x=%d", 1)
	logger.Output(0, xlogger.WarnLevel, "y=", 2)

	entries := a.snapshot()
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].level != xlogger.InfoLevel || entries[0].msg != "x=1\n" {
		t.Fatalf("Outputf entry = %+v", entries[0])
	}
	if entries[1].level != xlogger.WarnLevel || entries[1].msg != "y=2\n" {
		t.Fatalf("Output entry = %+v", entries[1])
	}
	for _, entry := range entries {
		if !strings.Contains(entry.caller, "xlogger_test.go:") {
			t.Fatalf("caller = %q, want xlogger_test.go", entry.caller)
		}
	}

	quiet := xlogger.New(a, xlogger.WithLevel(xlogger.ErrorLevel))
	quiet.Outputf(0, xlogger.InfoLevel, "hidden")
	quiet.Output(0, xlogger.WarnLevel, "hidden")
	if got := len(a.snapshot()); got != 2 {
		t.Fatalf("entries = %d, want 2 (filtered calls must stay quiet)", got)
	}
}

func TestTextAdapterFormat(t *testing.T) {
	var buf bytes.Buffer
	logger := xlogger.New(xlogger.NewTextAdapter(&buf), xlogger.WithCaller(true))
	logger.Infof("hello %s", "world")

	line := buf.String()
	pattern := regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} \[INFO\] xlogger/xlogger_test\.go:\d+ hello world\n$`)
	if !pattern.MatchString(line) {
		t.Fatalf("unexpected log line: %q", line)
	}
}

func TestTextAdapterWritesToEveryWriter(t *testing.T) {
	var first, second bytes.Buffer
	adapter := xlogger.NewTextAdapter(&first, &second)

	logger := xlogger.New(adapter)
	logger.Info("hello")
	if !strings.Contains(first.String(), "hello") {
		t.Fatalf("first writer %q missing log line", first.String())
	}
	if !strings.Contains(second.String(), "hello") {
		t.Fatalf("second writer %q missing log line", second.String())
	}
}

func TestFatalLogsAndExits(t *testing.T) {
	a := &captureAdapter{}
	var code int
	logger := xlogger.New(a, xlogger.WithExitFunc(func(c int) { code = c }))
	logger.Fatalf("boom %d", 7)

	entries := a.snapshot()
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].level != xlogger.FatalLevel || entries[0].msg != "boom 7\n" {
		t.Fatalf("unexpected entry: %+v", entries[0])
	}
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
}

func TestConcurrentSetLevelAndLog(t *testing.T) {
	logger := xlogger.NewDiscard()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				logger.Infof("message %d", j)
				logger.SetLevel(xlogger.Level(j % 6))
				_ = logger.Enabled(xlogger.InfoLevel)
			}
		}()
	}
	wg.Wait()
}
