//go:build !go1.16
// +build !go1.16

package compat

import (
	"crypto/rand"
	"encoding/hex"
	"io/ioutil"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var (
	Discard    = ioutil.Discard
	NopCloser  = ioutil.NopCloser
	ReadAll    = ioutil.ReadAll
	ReadFile   = ioutil.ReadFile
	WriteFile  = ioutil.WriteFile
	ReadDir    = readDir
	MkdirTemp  = ioutil.TempDir
	CreateTemp = createTemp
)

func createTemp(dir, pattern string) (*os.File, error) {
	prefix, suffix := pattern, ""
	if i := strings.LastIndex(pattern, "*"); i >= 0 {
		prefix, suffix = pattern[:i], pattern[i+1:]
	}
	for i := 0; i < 10000; i++ {
		name := prefix + randomName() + suffix
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			return f, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
	}
	return nil, &os.PathError{Op: "createtemp", Path: pattern, Err: os.ErrExist}
}

func randomName() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}

func readDir(name string) ([]DirEntry, error) {
	infos, err := ioutil.ReadDir(name)
	if err != nil {
		return nil, err
	}
	rs := make([]DirEntry, len(infos))
	for i, fi := range infos {
		rs[i] = fileInfoDirEntry{fi}
	}
	return rs, nil
}

type fileInfoDirEntry struct{ fi os.FileInfo }

func (e fileInfoDirEntry) Name() string { return e.fi.Name() }

func (e fileInfoDirEntry) IsDir() bool { return e.fi.IsDir() }

func (e fileInfoDirEntry) Type() FileMode { return e.fi.Mode() & os.ModeType }

func (e fileInfoDirEntry) Info() (FileInfo, error) { return e.fi, nil }
