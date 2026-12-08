//go:build go1.17
// +build go1.17

package compat

import "time"

// AppendFormat appends the time formatted by layout to b, avoiding the
// intermediate string that time.Time.Format allocates.
func AppendFormat(b []byte, t time.Time, layout string) []byte {
	return t.AppendFormat(b, layout)
}
