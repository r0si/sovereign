//go:build windows
// +build windows

package main

// qqClientRunning reports whether the QQ client is running, and its pid.
//
// It matters because the NTQQ databases are encrypted with a key that only exists
// inside the logged-in client process: with the client closed there is nothing to
// recover, and the collector must say so instead of implying the address book is
// empty.
func qqClientRunning() (int, bool) {
	for _, name := range []string{"QQ.exe", "QQNT.exe"} {
		if pid, err := findPIDByName(name); err == nil && pid != 0 {
			return int(pid), true
		}
	}
	return 0, false
}
