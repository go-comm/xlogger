//go:build go1.16
// +build go1.16

package compat

import (
	"io"
	"os"
)

var (
	Discard    = io.Discard
	NopCloser  = io.NopCloser
	ReadAll    = io.ReadAll
	ReadFile   = os.ReadFile
	WriteFile  = os.WriteFile
	ReadDir    = os.ReadDir
	CreateTemp = os.CreateTemp
	MkdirTemp  = os.MkdirTemp
)
