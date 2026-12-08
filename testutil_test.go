package xlogger_test

import (
	"os"
	"testing"

	"github.com/go-comm/xlogger/internal/compat"
)

// tempDir creates a temporary directory and registers cleanup on every Go
// version the module supports.
//
// It uses compat.MkdirTemp (ioutil.TempDir before go1.16) rather than
// t.TempDir, so the tests still compile on the minimum version declared in
// go.mod.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := compat.MkdirTemp("", "xlogger-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}
