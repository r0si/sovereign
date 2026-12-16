//go:build windows

package main

import "golang.org/x/sys/windows"

// hideAttachedConsole hides and releases any console window attached to this
// process. The desktop client is built as a Windows GUI binary (-H windowsgui),
// so it normally has no console; this covers launches from a console wrapper or
// debugger that kept a black console window on screen.
func hideAttachedConsole() {
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	user32 := windows.NewLazySystemDLL("user32.dll")
	procGetConsoleWindow := kernel32.NewProc("GetConsoleWindow")
	procFreeConsole := kernel32.NewProc("FreeConsole")
	procShowWindow := user32.NewProc("ShowWindow")

	hwnd, _, _ := procGetConsoleWindow.Call()
	if hwnd == 0 {
		return
	}
	procShowWindow.Call(hwnd, 0) // SW_HIDE
	_, _, _ = procFreeConsole.Call()
}
