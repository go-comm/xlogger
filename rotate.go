package xlogger

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-comm/xlogger/internal/compat"
)

// RotatingConfig configures a file writer that rotates by day and by size.
type RotatingConfig struct {
	// Dir is the log directory; default "logs".
	Dir string
	// Prefix is the file name prefix; default "app-".
	Prefix string
	// Ext is the file extension; default ".log".
	Ext string
	// MaxSize is the per-file byte limit; <= 0 disables rotation by size.
	MaxSize int64
	// MaxFiles is how many files to keep, counting the current one;
	// <= 0 keeps everything.
	MaxFiles int
	// MaxDays is how many days of history to keep, counting the current day;
	// volumes from older days are deleted. <= 0 disables cleanup by age.
	// The cutoff uses calendar arithmetic, so a DST transition cannot shift it.
	MaxDays int
	// Location decides which time zone a day belongs to; default is local.
	Location *time.Location
}

// RotatingWriter is an io.Writer that switches files on natural days and can
// split a day into volumes by size and keep only the newest ones, by count
// (MaxFiles) and by age (MaxDays).
//
// File names are <prefix><YYYY-MM-DD><ext>; when a day exceeds MaxSize the
// volumes get .001, .002 and so on. Every operation happens under the lock,
// so concurrent writes are safe.
type RotatingWriter struct {
	mu sync.Mutex

	dir      string
	prefix   string
	ext      string
	maxSize  int64
	maxFiles int
	maxDays  int
	loc      *time.Location
	now      func() time.Time

	file       *os.File
	year       int
	month      time.Month
	dayOfMonth int
	size       int64
	closed     bool
}

// NewRotatingWriter builds a rotating writer.
func NewRotatingWriter(cfg RotatingConfig) *RotatingWriter {
	if cfg.Dir == "" {
		cfg.Dir = "logs"
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "app-"
	}
	if cfg.Ext == "" {
		cfg.Ext = ".log"
	}
	if !strings.HasPrefix(cfg.Ext, ".") {
		cfg.Ext = "." + cfg.Ext
	}
	if cfg.Location == nil {
		cfg.Location = time.Local
	}
	return &RotatingWriter{
		dir:      cfg.Dir,
		prefix:   cfg.Prefix,
		ext:      cfg.Ext,
		maxSize:  cfg.MaxSize,
		maxFiles: cfg.MaxFiles,
		maxDays:  cfg.MaxDays,
		loc:      cfg.Location,
		now:      time.Now,
	}
}

// Write implements io.Writer.
func (w *RotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, os.ErrClosed
	}
	if err := w.prepareLocked(int64(len(p))); err != nil {
		return 0, err
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

// Close closes the current file; it may be called repeatedly.
func (w *RotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	f := w.file
	w.file = nil
	w.year, w.month, w.dayOfMonth = 0, 0, 0
	w.size = 0
	if f != nil {
		return f.Close()
	}
	return nil
}

// prepareLocked makes sure w.file points at today's file and that appending
// this record keeps it within MaxSize.
func (w *RotatingWriter) prepareLocked(need int64) error {
	now := w.now().In(w.loc)
	year, month, dayOfMonth := now.Date()
	if w.file != nil {
		sameDay := w.year == year && w.month == month && w.dayOfMonth == dayOfMonth
		if sameDay && (w.maxSize <= 0 || w.size == 0 || w.size+need <= w.maxSize) {
			return nil
		}
		w.closeLocked()
	}
	return w.openLocked(now, need)
}

func (w *RotatingWriter) openLocked(now time.Time, need int64) error {
	day := now.Format("2006-01-02")
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		return err
	}
	entries, err := w.scanLocked(day)
	if err != nil {
		return err
	}

	target, seq := "", 0
	if len(entries) > 0 {
		last := entries[len(entries)-1]
		seq = last.seq
		if w.maxSize <= 0 || last.size == 0 || last.size+need <= w.maxSize {
			target = last.path
		} else {
			seq = last.seq + 1
		}
	}
	isNew := target == ""
	if isNew {
		target = w.pathFor(day, seq)
	}

	f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		// A failed open must not leave the writer pointing at a closed file;
		// the next Write runs the whole sequence again.
		w.file = nil
		w.year, w.month, w.dayOfMonth = 0, 0, 0
		w.size = 0
		return err
	}
	size := int64(0)
	if fi, statErr := f.Stat(); statErr == nil {
		size = fi.Size()
	}
	w.file, w.size = f, size
	w.year, w.month, w.dayOfMonth = now.Date()

	if isNew {
		w.pruneLocked()
	}
	return nil
}

func (w *RotatingWriter) closeLocked() {
	if w.file != nil {
		_ = w.file.Close()
	}
	w.file = nil
	w.year, w.month, w.dayOfMonth = 0, 0, 0
	w.size = 0
}

// rotationEntry is one log volume belonging to a single day.
type rotationEntry struct {
	path string
	seq  int
	size int64
}

// scanLocked returns the volumes already present for a day, sorted by
// ascending sequence number.
func (w *RotatingWriter) scanLocked(day string) ([]rotationEntry, error) {
	des, err := compat.ReadDir(w.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var out []rotationEntry
	for _, de := range des {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		entryDay, seq, ok := w.parseLogName(name)
		if !ok || entryDay != day {
			continue
		}
		info, infoErr := de.Info()
		if infoErr != nil {
			continue
		}
		out = append(out, rotationEntry{
			path: filepath.Join(w.dir, name),
			seq:  seq,
			size: info.Size(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out, nil
}

func (w *RotatingWriter) pathFor(day string, seq int) string {
	name := w.prefix + day
	if seq > 0 {
		name += fmt.Sprintf(".%03d", seq)
	}
	return filepath.Join(w.dir, name+w.ext)
}

// pruneLocked deletes surplus files oldest first, ordered by (day, sequence):
// volumes older than MaxDays go first, then anything beyond MaxFiles.
func (w *RotatingWriter) pruneLocked() {
	if w.maxFiles <= 0 && w.maxDays <= 0 {
		return
	}
	des, err := compat.ReadDir(w.dir)
	if err != nil {
		return
	}

	type namedFile struct {
		name string
		day  string
		seq  int
	}
	var files []namedFile
	for _, de := range des {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		day, seq, ok := w.parseLogName(name)
		if !ok {
			continue
		}
		files = append(files, namedFile{name: name, day: day, seq: seq})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].day != files[j].day {
			return files[i].day < files[j].day
		}
		return files[i].seq < files[j].seq
	})

	current := ""
	if w.file != nil {
		current = filepath.Base(w.file.Name())
	}

	// Age comes first: volumes from days before the cutoff are deleted
	// whatever the file count is.
	if w.maxDays > 0 {
		// The cutoff is the oldest day that survives: with MaxDays 7 and
		// today counted as day 1, volumes from today-6 onwards stay. ISO
		// dates compare lexicographically, so day >= cutoff is the keep test.
		cutoff := w.now().In(w.loc).AddDate(0, 0, -(w.maxDays - 1)).Format("2006-01-02")
		kept := files[:0]
		for _, f := range files {
			// The file currently being written is never deleted: even if a
			// clock jump gives it an old day, it stays.
			if f.day < cutoff && f.name != current {
				_ = os.Remove(filepath.Join(w.dir, f.name))
				continue
			}
			kept = append(kept, f)
		}
		files = kept
	}

	if w.maxFiles <= 0 {
		return
	}

	for len(files) > w.maxFiles {
		// Never delete the file currently being written: even if a clock
		// jump makes its name sort first, it stays.
		if files[0].name == current {
			return
		}
		_ = os.Remove(filepath.Join(w.dir, files[0].name))
		files = files[1:]
	}
}

// parseLogName parses <prefix><date>[.NNN]<ext>. Files that do not match
// (for example app-notes.log) return ok=false, so prune never removes files
// belonging to someone else.
func (w *RotatingWriter) parseLogName(name string) (day string, seq int, ok bool) {
	if !strings.HasPrefix(name, w.prefix) || !strings.HasSuffix(name, w.ext) {
		return "", 0, false
	}
	rest := strings.TrimSuffix(strings.TrimPrefix(name, w.prefix), w.ext)
	const dateLen = len("2006-01-02")
	if len(rest) < dateLen {
		return "", 0, false
	}
	day = rest[:dateLen]
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return "", 0, false
	}
	tail := rest[dateLen:]
	if tail == "" {
		return day, 0, true
	}
	if !strings.HasPrefix(tail, ".") {
		return "", 0, false
	}
	n, err := strconv.Atoi(tail[1:])
	if err != nil {
		return "", 0, false
	}
	return day, n, true
}
