package xlogger

import "testing"

// TestFirstCallerEmpty checks that an empty or over-deep stack reports no
// caller instead of a fabricated ":0" location.
func TestFirstCallerEmpty(t *testing.T) {
	if got := firstCaller(nil); got != "" {
		t.Fatalf("firstCaller(nil) = %q, want empty", got)
	}
}

// TestParseLogName pins the file-name grammar prune relies on: only files that
// really belong to this writer may be parsed, everything else returns ok=false
// so prune never deletes a foreign file.
func TestParseLogName(t *testing.T) {
	w := &RotatingWriter{prefix: "app-", ext: ".log"}
	cases := []struct {
		name string
		day  string
		seq  int
		ok   bool
	}{
		{"app-2026-12-08.log", "2026-12-08", 0, true},
		{"app-2026-12-08.007.log", "2026-12-08", 7, true},
		{"app-2026-13-40.log", "", 0, false},       // not a real date
		{"app-notes.log", "", 0, false},            // no date where one should be
		{"app-2026-12-08.txt", "", 0, false},       // wrong extension
		{"other-app-2026-12-08.log", "", 0, false}, // wrong prefix
		{"app-2026-12-08.log.001", "", 0, false},   // extension not at the end
	}
	for _, tc := range cases {
		day, seq, ok := w.parseLogName(tc.name)
		if ok != tc.ok || (ok && (day != tc.day || seq != tc.seq)) {
			t.Errorf("parseLogName(%q) = (%q, %d, %v), want (%q, %d, %v)",
				tc.name, day, seq, ok, tc.day, tc.seq, tc.ok)
		}
	}
}
