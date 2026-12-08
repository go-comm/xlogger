package xlogger

import (
	"fmt"
	"testing"
)

// TestSprintfWithoutArgsIsLiteral checks that a format with no arguments is
// used as the record itself: a stray '%' is harmless instead of producing the
// standard library's "%!(NOVERB)" diagnostic.
func TestSprintfWithoutArgsIsLiteral(t *testing.T) {
	for _, format := range []string{"plain message", "100%", "100%%", "%s"} {
		if got := sprintf(format); got != format {
			t.Errorf("sprintf(%q) = %q, want %q", format, got, format)
		}
	}
}

// TestSprintfWithArgsMatchesFmt locks the formatting path to the standard
// library, including missing-argument diagnostics.
func TestSprintfWithArgsMatchesFmt(t *testing.T) {
	cases := []struct {
		format string
		args   []interface{}
	}{
		{"%d items", []interface{}{3}},
		{"%s=%v", []interface{}{"k", 1}},
		{"%s %d", []interface{}{1}},
		{"%d", []interface{}{"x"}},
	}
	for _, tc := range cases {
		got := sprintf(tc.format, tc.args...)
		want := fmt.Sprintf(tc.format, tc.args...)
		if got != want {
			t.Errorf("sprintf(%q, %v) = %q, want %q", tc.format, tc.args, got, want)
		}
	}
}

// TestSprintMatchesFmt locks the unformatted path to the standard library.
func TestSprintMatchesFmt(t *testing.T) {
	cases := [][]interface{}{
		nil,
		{"one string"},
		{"two", "strings"},
		{42},
		{"mixed", 42},
	}
	for _, args := range cases {
		if got, want := sprint(args...), fmt.Sprint(args...); got != want {
			t.Errorf("sprint(%v) = %q, want %q", args, got, want)
		}
	}
}
