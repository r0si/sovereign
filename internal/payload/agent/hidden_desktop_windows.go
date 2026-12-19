//go:build windows
// +build windows

package main

// Windows implementation of the hidden-desktop handlers (optional "screen"
// module). CreateDesktopW creates a desktop object that is not displayed on
// any monitor. The child is started with STARTUPINFO.lpDesktop pointing at
// that desktop, on the caller's current window station. A Job Object with
// KILL_ON_JOB_CLOSE bounds the whole child tree: terminating the job (or the
// agent exiting) ends every process launched on the hidden desktop. Only one
// hidden desktop is kept per agent; starting a second one stops the first.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	hdUser32             = syscall.NewLazyDLL("user32.dll")
	procHDCreateDesktopW = hdUser32.NewProc("CreateDesktopW")
	procHDCloseDesktop   = hdUser32.NewProc("CloseDesktop")
)

const (
	hdDesktopAllAccess = 0x01FF
	hdGenericAll       = 0x10000000
	hdCreateUnicodeEnv = 0x00000400
	hdUnicodeEnv       = 0x00000400
	hdCreateNewConsole = 0x00000010
	hdStartfUseDesktop = 0x00000001
)

type hdStartupInfoExW struct {
	StartupInfo   syscall.StartupInfo
	AttributeList uintptr
}

type hiddenDesktopProcess struct {
	id         string
	desktop    uintptr
	job        windows.Handle
	process    windows.Handle
	pid        uint32
	program    string
	desktopHex string
}

var (
	hdMu     sync.Mutex
	hdActive *hiddenDesktopProcess
	hdSeq    uint64
)

func hdResolveProgram(program string) (string, error) {
	candidate := program
	if !strings.ContainsAny(candidate, `\/`) {
		if found, err := exec.LookPath(candidate); err == nil {
			candidate = found
		}
	}
	if !filepath.IsAbs(candidate) {
		abs, err := filepath.Abs(candidate)
		if err != nil {
			return "", fmt.Errorf("hidden_desktop_start: cannot resolve executable %q: %v", program, err)
		}
		candidate = abs
	}
	st, err := os.Stat(candidate)
	if err != nil || st.IsDir() {
		return "", fmt.Errorf("hidden_desktop_start: executable not found: %q", program)
	}
	return candidate, nil
}

func startHiddenDesktop(program, args string) (string, error) {
	exe, err := hdResolveProgram(program)
	if err != nil {
		return "", err
	}

	hdMu.Lock()
	if hdActive != nil {
		prev := hdActive
		hdMu.Unlock()
		_, _ = stopHiddenDesktop(prev.id)
		hdMu.Lock()
	}
	hdSeq++
	seq := hdSeq
	hdMu.Unlock()

	id := fmt.Sprintf("hd-%d", seq)
	desktopName := "ZshellHD-" + id
	namePtr, err := syscall.UTF16PtrFromString(desktopName)
	if err != nil {
		return "", fmt.Errorf("hidden_desktop_start: desktop name: %v", err)
	}
	desktop, _, derr := procHDCreateDesktopW.Call(
		uintptr(unsafe.Pointer(namePtr)), 0, 0, 0, hdDesktopAllAccess, 0)
	if desktop == 0 {
		return "", fmt.Errorf("hidden_desktop_start: CreateDesktopW: %v (the current desktop must allow creating desktops)", derr)
	}

	job, jerr := windows.CreateJobObject(nil, nil)
	if jerr != nil {
		procHDCloseDesktop.Call(desktop)
		return "", fmt.Errorf("hidden_desktop_start: CreateJobObject: %v", jerr)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, serr := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); serr != nil {
		windows.CloseHandle(job)
		procHDCloseDesktop.Call(desktop)
		return "", fmt.Errorf("hidden_desktop_start: SetInformationJobObject: %v", serr)
	}

	// STARTUPINFO.lpDesktop = "WinSta0\<desktop>" — the window station name is
	// implied when the desktop is created on the caller's station, so the
	// bare desktop name is accepted by CreateProcess.
	cmdLine := quoteWinArg(exe)
	if args != "" {
		cmdLine += " " + args
	}
	appPtr, _ := syscall.UTF16PtrFromString(exe)
	cmdPtr, cerr := syscall.UTF16PtrFromString(cmdLine)
	if cerr != nil {
		windows.CloseHandle(job)
		procHDCloseDesktop.Call(desktop)
		return "", fmt.Errorf("hidden_desktop_start: command line: %v", cerr)
	}
	deskPtr, _ := syscall.UTF16PtrFromString(desktopName)
	si := hdStartupInfoExW{StartupInfo: syscall.StartupInfo{
		Cb:         uint32(unsafe.Sizeof(hdStartupInfoExW{})),
		Desktop:    deskPtr,
		Flags:      hdStartfUseDesktop,
		ShowWindow: 0, // SW_HIDE
	}}
	var pi syscall.ProcessInformation
	flags := uint32(hdCreateUnicodeEnv | hdCreateNewConsole)
	err = syscall.CreateProcess(appPtr, cmdPtr, nil, nil, false, flags, nil, nil, &si.StartupInfo, &pi)
	if err != nil {
		windows.CloseHandle(job)
		procHDCloseDesktop.Call(desktop)
		return "", fmt.Errorf("hidden_desktop_start: CreateProcess on hidden desktop: %v", err)
	}
	_ = windows.AssignProcessToJobObject(job, windows.Handle(pi.Process))
	windows.CloseHandle(windows.Handle(pi.Thread))

	proc := &hiddenDesktopProcess{
		id: id, desktop: desktop, job: job, process: windows.Handle(pi.Process), pid: pi.ProcessId,
		program: exe, desktopHex: desktopName,
	}
	hdMu.Lock()
	hdActive = proc
	hdMu.Unlock()
	return fmt.Sprintf("hidden_desktop started: id=%s pid=%d program=%q desktop=%s", id, pi.ProcessId, exe, desktopName), nil
}

func stopHiddenDesktop(id string) (string, error) {
	hdMu.Lock()
	proc := hdActive
	if proc == nil {
		hdMu.Unlock()
		if id != "" {
			return "", fmt.Errorf("hidden_desktop_stop: no active hidden desktop with id %s", id)
		}
		return "", fmt.Errorf("hidden_desktop_stop: no active hidden desktop")
	}
	if id != "" && id != proc.id {
		hdMu.Unlock()
		return "", fmt.Errorf("hidden_desktop_stop: active hidden desktop is %s, not %s", proc.id, id)
	}
	hdActive = nil
	hdMu.Unlock()

	windows.CloseHandle(proc.job) // KILL_ON_JOB_CLOSE ends the whole child tree
	windows.CloseHandle(proc.process)
	procHDCloseDesktop.Call(proc.desktop)
	return fmt.Sprintf("hidden_desktop stopped: id=%s pid=%d (job closed, desktop released)", proc.id, proc.pid), nil
}
