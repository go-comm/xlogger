package xlogger

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func fixedJSONTime() time.Time {
	return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
}

// TestJSONAdapterFormat checks the field order and the exact JSON line.
func TestJSONAdapterFormat(t *testing.T) {
	var buf bytes.Buffer
	a := NewJSONAdapterWithConfig(JSONConfig{
		TimeFormat: "2006-01-02T15:04:05Z07:00",
		Location:   time.UTC,
	}, &buf)
	a.now = fixedJSONTime

	if err := a.Output(InfoLevel, "db/store.go:1", "hello"); err != nil {
		t.Fatalf("Output: %v", err)
	}
	want := `{"time":"2026-01-02T03:04:05Z","level":"INFO","caller":"db/store.go:1","msg":"hello"}` + "\n"
	if got := buf.String(); got != want {
		t.Fatalf("line = %q, want %q", got, want)
	}
}

// TestJSONAdapterEscapesMessage checks that special bytes are escaped and do
// not break the one-record-per-line framing.
func TestJSONAdapterEscapesMessage(t *testing.T) {
	var buf bytes.Buffer
	a := NewJSONAdapter(&buf)
	a.now = fixedJSONTime

	msg := "quote:\" slash:\\ newline:\n tab:\t ctrl:\x01 html:<>& sep:\u2028"
	if err := a.Output(WarnLevel, "", msg); err != nil {
		t.Fatalf("Output: %v", err)
	}

	line := buf.String()
	if n := strings.Count(line, "\n"); n != 1 {
		t.Fatalf("physical newlines = %d, want 1: %q", n, line)
	}

	var rec struct {
		Time   string `json:"time"`
		Level  string `json:"level"`
		Caller string `json:"caller"`
		Msg    string `json:"msg"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSuffix(line, "\n")), &rec); err != nil {
		t.Fatalf("output is not valid JSON: %v: %q", err, line)
	}
	if rec.Msg != msg {
		t.Fatalf("msg = %q, want %q", rec.Msg, msg)
	}
	if rec.Level != "WARN" {
		t.Fatalf("level = %q, want WARN", rec.Level)
	}
	if rec.Caller != "" {
		t.Fatalf("caller = %q, want empty", rec.Caller)
	}
}

// TestJSONAdapterInvalidUTF8 checks that malformed UTF-8 is replaced instead of
// producing invalid JSON.
func TestJSONAdapterInvalidUTF8(t *testing.T) {
	var buf bytes.Buffer
	a := NewJSONAdapter(&buf)
	a.now = fixedJSONTime

	msg := "pre" + string([]byte{0xff, 0xfe}) + "post"
	if err := a.Output(InfoLevel, "", msg); err != nil {
		t.Fatalf("Output: %v", err)
	}

	line := strings.TrimSuffix(buf.String(), "\n")
	if !json.Valid([]byte(line)) {
		t.Fatalf("invalid JSON: %q", line)
	}
	var rec struct {
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !strings.Contains(rec.Msg, "\ufffd") {
		t.Fatalf("msg = %q, want replacement rune", rec.Msg)
	}
}

// TestJSONAdapterTruncates checks that the escaped message is cut so the whole
// line stays within MaxBufferSize and the JSON remains valid.
func TestJSONAdapterTruncates(t *testing.T) {
	const max = 128
	var buf bytes.Buffer
	a := NewJSONAdapterWithConfig(JSONConfig{MaxBufferSize: max}, &buf)
	a.now = fixedJSONTime

	msg := strings.Repeat(`"`, max) // every quote expands to two output bytes
	if err := a.Output(InfoLevel, "db/store.go:1", msg); err != nil {
		t.Fatalf("Output: %v", err)
	}

	line := buf.String()
	if len(line) > max {
		t.Fatalf("line length = %d, want <= %d", len(line), max)
	}
	if !strings.HasSuffix(line, "\n") {
		t.Fatalf("line = %q, want trailing newline", line)
	}
	var rec struct {
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSuffix(line, "\n")), &rec); err != nil {
		t.Fatalf("output is not valid JSON: %v: %q", err, line)
	}
	if !strings.HasSuffix(rec.Msg, truncatedMarker) {
		t.Fatalf("msg = %q, want suffix %q", rec.Msg, truncatedMarker)
	}
}

// TestJSONEscapingMatchesEncodingJSON checks the encoder against encoding/json
// for every byte except \b and \f, whose spelling changed between Go versions
// (both \b and \u0008 are valid JSON). Those two are checked for round-trip
// below.
func TestJSONEscapingMatchesEncodingJSON(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 256; i++ {
		if i == '\b' || i == '\f' {
			continue
		}
		b.WriteByte(byte(i))
	}
	b.WriteString("中文")
	b.WriteRune('\u2028')
	b.WriteRune('\u2029')
	b.WriteString("\U0001F600")
	s := b.String()

	want, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	got := appendJSONString(nil, s)
	if string(got) != string(want) {
		t.Fatalf("escaping differs:\n got %q\nwant %q", got, want)
	}

	for _, s := range []string{"\b", "\f"} {
		enc := appendJSONString(nil, s)
		if !json.Valid(enc) {
			t.Fatalf("%q encoded as invalid JSON: %q", s, enc)
		}
		var dec string
		if err := json.Unmarshal(enc, &dec); err != nil {
			t.Fatalf("Unmarshal(%q): %v", enc, err)
		}
		if dec != s {
			t.Fatalf("round-trip %q = %q", s, dec)
		}
	}
}

func TestJSONAdapterWritesToEveryWriter(t *testing.T) {
	var one, two bytes.Buffer
	a := NewJSONAdapter(&one, &two)
	if err := a.Output(InfoLevel, "", "hello"); err != nil {
		t.Fatalf("Output: %v", err)
	}
	if one.String() != two.String() {
		t.Fatalf("writers differ: %q vs %q", one.String(), two.String())
	}
	if one.Len() == 0 {
		t.Fatal("writers received nothing")
	}
}

func TestJSONAdapterWithoutWritersDiscards(t *testing.T) {
	a := NewJSONAdapter()
	if err := a.Output(InfoLevel, "", "dropped"); err != nil {
		t.Fatalf("Output: %v", err)
	}
}
