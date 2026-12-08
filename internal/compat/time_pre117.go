//go:build !go1.17
// +build !go1.17

package compat

import "time"

// AppendFormat appends the time formatted by layout to b.
//
// time.Time.AppendFormat arrived in go1.17; the fallback formats into a string
// first, so it is only used on older toolchains.
func AppendFormat(b []byte, t time.Time, layout string) []byte {
	return append(b, t.Format(layout)...)
}
