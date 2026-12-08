//go:build !go1.21
// +build !go1.21

package compat

import "unsafe"

// BytesToStr converts b into a string without copying.
//
// Note: the returned string shares its memory with b, so changing b afterwards
// changes the string. Do not use the result as a map key or cache it for long;
// take an independent copy with string(b) when you need one.
func BytesToStr(b []byte) string {
	bh := (*[3]uintptr)(unsafe.Pointer(&b))
	sh := [2]uintptr{bh[0], bh[1]}
	return *(*string)(unsafe.Pointer(&sh))
}

// StrToBytes converts s into a []byte without copying.
//
// Note: the returned slice points at read-only string memory and must never be
// written to (a write may segfault); take a writable copy with []byte(s) when
// you need one.
func StrToBytes(s string) []byte {
	sh := (*[2]uintptr)(unsafe.Pointer(&s))
	bh := [3]uintptr{sh[0], sh[1], sh[1]}
	return *(*[]byte)(unsafe.Pointer(&bh))
}
