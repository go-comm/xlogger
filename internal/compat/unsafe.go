//go:build go1.21
// +build go1.21

package compat

import "unsafe"

// BytesToStr converts b into a string without copying.
//
// Note: the returned string shares its memory with b, so changing b afterwards
// changes the string. Do not use the result as a map key or cache it for long;
// take an independent copy with string(b) when you need one.
func BytesToStr(b []byte) string {
	return unsafe.String(unsafe.SliceData(b), len(b))
}

// StrToBytes converts s into a []byte without copying.
//
// Note: the returned slice points at read-only string memory and must never be
// written to (a write may segfault); take a writable copy with []byte(s) when
// you need one.
func StrToBytes(s string) []byte {
	return unsafe.Slice(unsafe.StringData(s), len(s))
}
