package xlogger_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-comm/xlogger"
	"github.com/go-comm/xlogger/internal/compat"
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

func TestRotatingWriterWritesToDatedFile(t *testing.T) {
	dir := tempDir(t)
	w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: dir})
	if _, err := w.Write([]byte("hello\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	path := filepath.Join(dir, "app-"+time.Now().Format("2006-01-02")+".log")
	data, err := compat.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", path, err)
	}
	if string(data) != "hello\n" {
		t.Fatalf("file = %q, want %q", data, "hello\n")
	}
}

func TestRotatingWriterRotatesBySize(t *testing.T) {
	dir := tempDir(t)
	w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: dir, MaxSize: 10})
	for i := 0; i < 2; i++ {
		if _, err := w.Write([]byte("aaaaaa")); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	files := logFiles(t, dir)
	if len(files) != 2 {
		t.Fatalf("files = %v, want 2", files)
	}
	day := time.Now().Format("2006-01-02")
	want := map[string]bool{
		"app-" + day + ".log":     true,
		"app-" + day + ".001.log": true,
	}
	for _, name := range files {
		if !want[name] {
			t.Fatalf("unexpected file %q (all: %v)", name, files)
		}
	}
}

func TestRotatingWriterRetainsMaxFiles(t *testing.T) {
	dir := tempDir(t)
	w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: dir, MaxSize: 4, MaxFiles: 2})
	for i := 0; i < 4; i++ {
		if _, err := w.Write([]byte("aaaa")); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	day := time.Now().Format("2006-01-02")
	want := map[string]bool{
		"app-" + day + ".002.log": true,
		"app-" + day + ".003.log": true,
	}
	files := logFiles(t, dir)
	if len(files) != len(want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
	for _, name := range files {
		if !want[name] {
			t.Fatalf("kept %q, want only the two newest volumes (all: %v)", name, files)
		}
	}
}

func TestRotatingWriterPruneLeavesUnrelatedFiles(t *testing.T) {
	dir := tempDir(t)
	unrelated := filepath.Join(dir, "app-notes.log")
	if err := compat.WriteFile(unrelated, []byte("keep me"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: dir, MaxSize: 4, MaxFiles: 1})
	for i := 0; i < 3; i++ {
		if _, err := w.Write([]byte("aaaa")); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unrelated file was removed: %v", err)
	}
}

func TestRotatingWriterAppendsAfterReopen(t *testing.T) {
	dir := tempDir(t)
	cfg := xlogger.RotatingConfig{Dir: dir}

	w1 := xlogger.NewRotatingWriter(cfg)
	if _, err := w1.Write([]byte("first\n")); err != nil {
		t.Fatalf("first Write: %v", err)
	}
	if err := w1.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}

	w2 := xlogger.NewRotatingWriter(cfg)
	if _, err := w2.Write([]byte("second\n")); err != nil {
		t.Fatalf("second Write: %v", err)
	}
	if err := w2.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}

	path := filepath.Join(dir, "app-"+time.Now().Format("2006-01-02")+".log")
	data, err := compat.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "first\nsecond\n" {
		t.Fatalf("file = %q, want both records", data)
	}
}

func TestRotatingWriterWriteAfterCloseFails(t *testing.T) {
	w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: tempDir(t)})
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := w.Write([]byte("x")); err == nil {
		t.Fatal("Write after Close succeeded, want error")
	}
}

// TestRotatingWriterConcurrentWrites checks that concurrent writes are all
// preserved exactly once while volumes rotate. Run it with -race to also check
// the locking.
func TestRotatingWriterConcurrentWrites(t *testing.T) {
	dir := tempDir(t)
	// MaxFiles is 0 so every volume stays for verification; MaxSize forces
	// frequent rotation.
	w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: dir, MaxSize: 64})

	const goroutines = 4
	const perGoroutine = 50
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				line := fmt.Sprintf("g%02d-%03d\n", g, i)
				if _, err := w.Write([]byte(line)); err != nil {
					t.Errorf("Write: %v", err)
					return
				}
			}
		}(g)
	}
	wg.Wait()
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	var all strings.Builder
	for _, name := range logFiles(t, dir) {
		data, err := compat.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("ReadFile(%s): %v", name, err)
		}
		all.Write(data)
	}
	got := all.String()

	for g := 0; g < goroutines; g++ {
		for i := 0; i < perGoroutine; i++ {
			line := fmt.Sprintf("g%02d-%03d\n", g, i)
			if n := strings.Count(got, line); n != 1 {
				t.Fatalf("record %q appears %d times, want 1", line, n)
			}
		}
	}
}

func logFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := compat.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}
