//go:build go1.16
// +build go1.16

package compat

import (
	"io/fs"
)

var (
	ErrInvalid    = fs.ErrInvalid
	ErrPermission = fs.ErrPermission
	ErrExist      = fs.ErrExist
	ErrNotExist   = fs.ErrNotExist
	ErrClosed     = fs.ErrClosed
)

type (
	FileInfo  = fs.FileInfo
	FileMode  = fs.FileMode
	PathError = fs.PathError
)

type (
	FS          = fs.FS
	File        = fs.File
	DirEntry    = fs.DirEntry
	ReadDirFile = fs.ReadDirFile
)
