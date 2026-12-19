//go:build windows
// +build windows

package main

// Windows implementation of the two-way chat window (optional "interaction"
// module). One UI goroutine owns one topmost window: a read-only multiline
// transcript, a single-line reply box and a Send button. Replies typed by the
// target user are appended to the session transcript and returned by the next
// remote_chat_send. Operator text is displayed, never executed.

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	chatUser32           = syscall.NewLazyDLL("user32.dll")
	chatKernel32         = syscall.NewLazyDLL("kernel32.dll")
	procChatRegister     = chatUser32.NewProc("RegisterClassExW")
	procChatUnregister   = chatUser32.NewProc("UnregisterClassW")
	procChatCreateWinEx  = chatUser32.NewProc("CreateWindowExW")
	procChatDestroyWin   = chatUser32.NewProc("DestroyWindow")
	procChatShowWindow   = chatUser32.NewProc("ShowWindow")
	procChatUpdateWindow = chatUser32.NewProc("UpdateWindow")
	procChatSetFore      = chatUser32.NewProc("SetForegroundWindow")
	procChatGetMessage   = chatUser32.NewProc("GetMessageW")
	procChatTranslate    = chatUser32.NewProc("TranslateMessage")
	procChatDispatch     = chatUser32.NewProc("DispatchMessageW")
	procChatPostMessage  = chatUser32.NewProc("PostMessageW")
	procChatSetWindowTxt = chatUser32.NewProc("SetWindowTextW")
	procChatGetWindowTxt = chatUser32.NewProc("GetWindowTextW")
	procChatGetTxtLen    = chatUser32.NewProc("GetWindowTextLengthW")
	procChatMoveWindow   = chatUser32.NewProc("MoveWindow")
	procChatGetClientRct = chatUser32.NewProc("GetClientRect")
	procChatGetMetrics   = chatUser32.NewProc("GetSystemMetrics")
	procChatGetModule    = chatKernel32.NewProc("GetModuleHandleW")
)

const (
	chatWsChild       = 0x40000000
	chatWsVisible     = 0x10000000
	chatWsBorder      = 0x00800000
	chatWsVScroll     = 0x00200000
	chatWsCaption     = 0x00C00000
	chatWsSysMenu     = 0x00080000
	chatWsMinimizeBox = 0x00020000
	chatWsPopup       = 0x80000000

	chatEsMultiline   = 0x0004
	chatEsAutoHScroll = 0x0080
	chatEsAutoVScroll = 0x0040
	chatEsReadOnly    = 0x0800

	chatWsExTopmost    = 0x00000008
	chatWsExClientEdge = 0x00000200
	chatWsExAppWindow  = 0x00040000

	chatWmSize      = 0x0005
	chatWmClose     = 0x0010
	chatWmCommand   = 0x0111
	chatWmAppRerend = 0x8001 // WM_APP + 1
	chatSwShow      = 5
	chatSmCxScreen  = 0
	chatSmCyScreen  = 1
	chatCwUseDef    = 0x80000000
	chatBnClicked   = 0

	chatIDTranscript = 103
	chatIDInput      = 101
	chatIDSend       = 102
)

type chatWndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type chatMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X       int32
	Y       int32
}

type chatRect struct {
	Left, Top, Right, Bottom int32
}

var (
	chatWndMapMu sync.Mutex
	chatWndMap   = map[uintptr]*chatSession{}
	chatWndProc  = syscall.NewCallback(chatWindowProc)
)

func chatWndSession(hwnd uintptr) *chatSession {
	chatWndMapMu.Lock()
	defer chatWndMapMu.Unlock()
	return chatWndMap[hwnd]
}

func mustChatPtr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		empty, _ := syscall.UTF16PtrFromString("")
		return empty
	}
	return p
}

func chatWindowProc(hwnd, umsg, wparam, lparam uintptr) (ret uintptr) {
	defer func() {
		if r := recover(); r != nil {
			ret = 0
		}
	}()
	s := chatWndSession(hwnd)
	switch uint32(umsg) {
	case chatWmSize:
		if s != nil {
			chatLayoutChildren(s, hwnd)
		}
		return 0
	case chatWmCommand:
		if s == nil || (uint32(wparam)>>16) != chatBnClicked {
			return 0
		}
		if (wparam & 0xffff) == chatIDSend {
			chatHandleSendClick(s)
		}
		return 0
	case chatWmAppRerend:
		if s != nil {
			chatRenderTranscript(s)
		}
		return 0
	case chatWmClose:
		if s != nil {
			s.mu.Lock()
			s.closed = true
			if s.closedReason == "" {
				s.closedReason = "closed by the window (operator or target user)"
			}
			s.mu.Unlock()
		}
		procChatDestroyWin.Call(hwnd)
		return 0
	}
	return 0
}

// chatHandleSendClick reads the reply box, appends the sanitised reply to the
// transcript and clears the box. Runs on the window's UI thread.
func chatHandleSendClick(s *chatSession) {
	s.mu.Lock()
	input := s.hwndInput
	s.mu.Unlock()
	if input == 0 {
		return
	}
	n, _, _ := procChatGetTxtLen.Call(input)
	if n == 0 {
		return
	}
	buf := make([]uint16, n+1)
	procChatGetWindowTxt.Call(input, uintptr(unsafe.Pointer(&buf[0])), n+1)
	text, err := sanitizeChatText(syscall.UTF16ToString(buf))
	if err != nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.appendLocked(chatRolesUser, text)
	s.mu.Unlock()
	procChatSetWindowTxt.Call(input, uintptr(unsafe.Pointer(mustChatPtr(""))))
	chatRenderTranscript(s)
}

// chatLayoutChildren positions the transcript, reply box and Send button for
// the window's client area.
func chatLayoutChildren(s *chatSession, hwnd uintptr) {
	var rc chatRect
	procChatGetClientRct.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w := int(rc.Right - rc.Left)
	h := int(rc.Bottom - rc.Top)
	if w < 120 || h < 110 {
		return
	}
	const margin = 10
	const inputH = 28
	const buttonW = 80
	inputY := h - margin - inputH
	transcriptH := inputY - margin
	if transcriptH < 40 {
		transcriptH = 40
	}
	s.mu.Lock()
	tr, in, btn := s.hwndTranscript, s.hwndInput, s.hwndSend
	s.mu.Unlock()
	if tr != 0 {
		procChatMoveWindow.Call(tr, margin, margin, uintptr(w-margin*2), uintptr(transcriptH), 1)
	}
	if in != 0 {
		procChatMoveWindow.Call(in, margin, uintptr(inputY), uintptr(w-margin*2-buttonW-margin), uintptr(inputH), 1)
	}
	if btn != 0 {
		procChatMoveWindow.Call(btn, uintptr(w-margin-buttonW), uintptr(inputY), uintptr(buttonW), uintptr(inputH), 1)
	}
}

// chatRenderTranscript copies the transcript into the read-only edit control.
// It is called from the window procedure / UI thread only.
func chatRenderTranscript(s *chatSession) {
	s.mu.Lock()
	tr := s.hwndTranscript
	lines := s.snapshotLinesLocked()
	s.mu.Unlock()
	if tr == 0 {
		return
	}
	text := strings.TrimRight(formatChatTranscript(lines, true), "\r\n")
	procChatSetWindowTxt.Call(tr, uintptr(unsafe.Pointer(mustChatPtr(text))))
}

// chatRefreshWindow asks the window's UI thread to re-render the transcript
// after the operator appended a line. Safe from any goroutine.
func chatRefreshWindow(s *chatSession) {
	if s == nil {
		return
	}
	s.mu.Lock()
	hwnd := s.hwnd
	s.mu.Unlock()
	if hwnd != 0 {
		procChatPostMessage.Call(hwnd, chatWmAppRerend, 0, 0)
	}
}

// chatCloseWindow posts WM_CLOSE to the session's window. The window
// procedure marks the session closed and destroys the window.
func chatCloseWindow(s *chatSession) {
	if s == nil {
		return
	}
	s.mu.Lock()
	hwnd := s.hwnd
	s.mu.Unlock()
	if hwnd != 0 {
		procChatPostMessage.Call(hwnd, chatWmClose, 0, 0)
	}
}

// runChatSession creates the window on a locked OS thread, publishes ready and
// pumps messages until the window is destroyed. On any failure it closes ready
// with an error and finishes the session.
func runChatSession(s *chatSession) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	width, height := chatDefaultWindowWidth, chatDefaultWindowHeight
	style := uintptr(chatWsCaption | chatWsSysMenu | chatWsMinimizeBox)
	exStyle := uintptr(chatWsExTopmost | chatWsExAppWindow)
	x, y := uintptr(chatCwUseDef), uintptr(chatCwUseDef)
	if s.lock {
		// A full-screen topmost popup covers the work area while the chat is
		// open. It is not a Winlogon lock screen: the operator ends it with
		// remote_chat_close and it never installs anything.
		style = chatWsPopup | chatWsVisible
		exStyle = chatWsExTopmost | chatWsExAppWindow
		sw, _, _ := procChatGetMetrics.Call(chatSmCxScreen)
		sh, _, _ := procChatGetMetrics.Call(chatSmCyScreen)
		if sw == 0 || sh == 0 {
			chatCloseReady(s, fmt.Errorf("cannot resolve the screen size for lock mode"))
			return
		}
		width, height = int(sw), int(sh)
		x, y = 0, 0
	}

	className := "ZshellChat" + strings.TrimPrefix(s.id, chatSessionIDPrefix)
	classPtr, cerr := syscall.UTF16PtrFromString(className)
	if cerr != nil {
		chatCloseReady(s, fmt.Errorf("class name: %v", cerr))
		return
	}
	titlePtr, terr := syscall.UTF16PtrFromString(chatDefaultWindowTitle)
	if terr != nil {
		chatCloseReady(s, fmt.Errorf("window title: %v", terr))
		return
	}
	hinst, _, _ := procChatGetModule.Call(0)
	wc := chatWndClassExW{
		CbSize:        uint32(unsafe.Sizeof(chatWndClassExW{})),
		Style:         0x0003, // CS_HREDRAW | CS_VREDRAW
		LpfnWndProc:   chatWndProc,
		HInstance:     hinst,
		HbrBackground: 6, // COLOR_WINDOW + 1
		LpszClassName: classPtr,
	}
	atom, _, rerr := procChatRegister.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		chatCloseReady(s, fmt.Errorf("RegisterClassExW(chat): %v", rerr))
		return
	}
	hwnd, _, werr := procChatCreateWinEx.Call(
		exStyle, uintptr(unsafe.Pointer(classPtr)), uintptr(unsafe.Pointer(titlePtr)),
		style, x, y, uintptr(width), uintptr(height), 0, 0, hinst, 0)
	if hwnd == 0 {
		procChatUnregister.Call(uintptr(unsafe.Pointer(classPtr)), hinst)
		chatCloseReady(s, fmt.Errorf("CreateWindowExW(chat): %v", werr))
		return
	}
	chatWndMapMu.Lock()
	chatWndMap[hwnd] = s
	chatWndMapMu.Unlock()

	s.mu.Lock()
	s.width, s.height = width, height
	s.hwnd = hwnd
	s.mu.Unlock()

	// Child controls are created after the frame window exists and on the
	// same UI thread that pumps messages for them.
	editClass := mustChatPtr("EDIT")
	buttonClass := mustChatPtr("BUTTON")
	empty := mustChatPtr("")
	sendLabel := mustChatPtr("Send")
	trHwnd, _, _ := procChatCreateWinEx.Call(
		chatWsExClientEdge,
		uintptr(unsafe.Pointer(editClass)), uintptr(unsafe.Pointer(empty)),
		chatWsChild|chatWsVisible|chatWsBorder|chatWsVScroll|chatEsMultiline|chatEsReadOnly|chatEsAutoVScroll,
		0, 0, 0, 0, hwnd, chatIDTranscript, hinst, 0)
	inHwnd, _, _ := procChatCreateWinEx.Call(
		chatWsExClientEdge,
		uintptr(unsafe.Pointer(editClass)), uintptr(unsafe.Pointer(empty)),
		chatWsChild|chatWsVisible|chatWsBorder|chatEsAutoHScroll,
		0, 0, 0, 0, hwnd, chatIDInput, hinst, 0)
	btnHwnd, _, _ := procChatCreateWinEx.Call(
		0,
		uintptr(unsafe.Pointer(buttonClass)), uintptr(unsafe.Pointer(sendLabel)),
		chatWsChild|chatWsVisible,
		0, 0, 0, 0, hwnd, chatIDSend, hinst, 0)
	s.mu.Lock()
	s.hwndTranscript, s.hwndInput, s.hwndSend = trHwnd, inHwnd, btnHwnd
	s.mu.Unlock()

	chatLayoutChildren(s, hwnd)
	chatRenderTranscript(s)
	procChatShowWindow.Call(hwnd, chatSwShow)
	procChatUpdateWindow.Call(hwnd)
	procChatSetFore.Call(hwnd)
	chatCloseReady(s, nil)

	var msg chatMsg
	for {
		r, _, _ := procChatGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procChatTranslate.Call(uintptr(unsafe.Pointer(&msg)))
		procChatDispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}

	chatWndMapMu.Lock()
	delete(chatWndMap, hwnd)
	chatWndMapMu.Unlock()
	procChatUnregister.Call(uintptr(unsafe.Pointer(classPtr)), hinst)

	s.mu.Lock()
	if s.closedReason == "" {
		s.closedReason = "window closed"
	}
	s.closed = true
	s.mu.Unlock()
	chatSessionRemove(s)
	s.finish()
}
