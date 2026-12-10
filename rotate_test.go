package xlogger_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-comm/xlogger"
	"github.com/go-comm/xlogger/internal/compat"
)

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

// TestRotatingWriterRetainsMaxDays checks that volumes older than MaxDays are
// deleted while newer ones survive.
func TestRotatingWriterRetainsMaxDays(t *testing.T) {
	dir := tempDir(t)
	// Seed two volumes: one 10 days old (deleted) and one 6 days old (kept,
	// because MaxDays 7 counts today as day 1, so the cutoff is today-6).
	for _, back := range []int{-10, -6} {
		day := time.Now().AddDate(0, 0, back).Format("2006-01-02")
		path := filepath.Join(dir, "app-"+day+".log")
		if err := compat.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatalf("WriteFile(%s): %v", path, err)
		}
	}

	w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: dir, MaxDays: 7})
	if _, err := w.Write([]byte("hello\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	old := time.Now().AddDate(0, 0, -10).Format("2006-01-02")
	if _, err := os.Stat(filepath.Join(dir, "app-"+old+".log")); !os.IsNotExist(err) {
		t.Fatalf("10-day-old file still present, want it deleted")
	}
	recent := time.Now().AddDate(0, 0, -6).Format("2006-01-02")
	if _, err := os.Stat(filepath.Join(dir, "app-"+recent+".log")); err != nil {
		t.Fatalf("6-day-old file was deleted: %v", err)
	}
}

// TestRotatingWriterMaxDaysZeroKeepsOldFiles checks the default: without
// MaxDays nothing is removed by age.
func TestRotatingWriterMaxDaysZeroKeepsOldFiles(t *testing.T) {
	dir := tempDir(t)
	old := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	path := filepath.Join(dir, "app-"+old+".log")
	if err := compat.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: dir})
	if _, err := w.Write([]byte("hello\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("old file was removed: %v", err)
	}
}

// TestRotatingWriterMaxDaysAndMaxFilesCoexist checks that the age filter runs
// first and MaxFiles still applies afterwards: a 30-day-old volume is dropped
// by age, and the count limit then keeps only the two newest volumes.
func TestRotatingWriterMaxDaysAndMaxFilesCoexist(t *testing.T) {
	dir := tempDir(t)
	old := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	if err := compat.WriteFile(filepath.Join(dir, "app-"+old+".log"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	w := xlogger.NewRotatingWriter(xlogger.RotatingConfig{Dir: dir, MaxSize: 4, MaxDays: 7, MaxFiles: 2})
	for i := 0; i < 3; i++ {
		if _, err := w.Write([]byte("aaaa")); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	day := time.Now().Format("2006-01-02")
	want := map[string]bool{
		"app-" + day + ".001.log": true,
		"app-" + day + ".002.log": true,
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
