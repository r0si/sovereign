//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

// The 32-byte SQLCipher master key exists only in the live WeChat process
// (WeChatWin.dll), so reading chat history requires taking it from memory while
// the client is logged in. The per-build RVAs come from PyWxDump and live in
// wechat_key_offsets.go; the SQLCipher work itself is portable and sits in
// wechat_sqlcipher.go.
const (
	weChatWinDLL  = "wechatwin.dll"
	weChatExeName = "wechat.exe"
)

// weChatLive is a running client whose key can be read.
type weChatLive struct {
	pid     uint32
	version string
	base    uintptr
}

// findWeChatProcess locates WeChat.exe and its WeChatWin.dll base. The helper
// processes (WeChatAppEx, WeChatOCR, WeChatPlayer, ...) carry no database key.
func findWeChatProcess() (*weChatLive, error) {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(0x00000002, 0)
	if snap == 0 || snap == uintptr(syscall.InvalidHandle) {
		return nil, fmt.Errorf("process snapshot failed")
	}
	defer procCloseHandle.Call(snap)

	var pe processEntry32
	pe.dwSize = uint32(unsafe.Sizeof(pe))
	ret, _, _ := procProcess32First.Call(snap, uintptr(unsafe.Pointer(&pe)))
	for ret != 0 {
		if strings.ToLower(syscall.UTF16ToString(pe.szExeFile[:])) == weChatExeName {
			if live, err := inspectWeChatProcess(pe.th32ProcessID); err == nil {
				return live, nil
			}
		}
		ret, _, _ = procProcess32Next.Call(snap, uintptr(unsafe.Pointer(&pe)))
	}
	return nil, fmt.Errorf("WeChat.exe is not running (the key exists only in the live process)")
}

// inspectWeChatProcess resolves the module base address and file version of one
// candidate process.
func inspectWeChatProcess(pid uint32) (*weChatLive, error) {
	snap, _, _ := procCreateToolhelp32Snapshot.Call(0x00000008|0x00000010, uintptr(pid))
	if snap == 0 || snap == uintptr(syscall.InvalidHandle) {
		return nil, fmt.Errorf("module snapshot failed")
	}
	defer procCloseHandle.Call(snap)

	var me moduleEntry32
	me.dwSize = uint32(unsafe.Sizeof(me))
	ret, _, _ := procModule32FirstW.Call(snap, uintptr(unsafe.Pointer(&me)))
	for ret != 0 {
		if strings.ToLower(syscall.UTF16ToString(me.szModule[:])) == weChatWinDLL {
			if me.modBaseAddr == nil {
				return nil, fmt.Errorf("WeChatWin.dll has no base address")
			}
			version := peFileVersion(me.szExePath[:])
			if version == "" {
				return nil, fmt.Errorf("cannot read the WeChatWin.dll version")
			}
			return &weChatLive{pid: pid, version: version, base: uintptr(unsafe.Pointer(me.modBaseAddr))}, nil
		}
		ret, _, _ = procModule32NextW.Call(snap, uintptr(unsafe.Pointer(&me)))
	}
	return nil, fmt.Errorf("WeChatWin.dll is not loaded")
}

// peFileVersion reads VS_FIXEDFILEINFO from a PE without loading it. An empty
// result means "unknown build", which the caller treats as unsupported rather
// than guessing an offset.
func peFileVersion(path []uint16) string {
	ver := syscall.NewLazyDLL("version.dll")
	getSize := ver.NewProc("GetFileVersionInfoSizeW")
	getInfo := ver.NewProc("GetFileVersionInfoW")
	query := ver.NewProc("VerQueryValueW")

	size, _, _ := getSize.Call(uintptr(unsafe.Pointer(&path[0])), 0)
	if size == 0 {
		return ""
	}
	buf := make([]byte, size)
	if ret, _, _ := getInfo.Call(uintptr(unsafe.Pointer(&path[0])), 0, uintptr(size), uintptr(unsafe.Pointer(&buf[0]))); ret == 0 {
		return ""
	}
	sub, _ := syscall.UTF16PtrFromString(`\`)
	var out unsafe.Pointer
	var outLen uint32
	if ret, _, _ := query.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(sub)), uintptr(unsafe.Pointer(&out)), uintptr(unsafe.Pointer(&outLen))); ret == 0 || outLen < 52 {
		return ""
	}
	// VS_FIXEDFILEINFO stores the version as two DWORDs at offset 8:
	//   dwFileVersionMS = major<<16 | minor   (3,9   -> 0x00030009)
	//   dwFileVersionLS = build<<16 | revision (12,51 -> 0x000C0033)
	// Little-endian word order is therefore minor,major,build? no: the low word
	// of MS is the MINOR number and the high word is MAJOR; the low word of LS is
	// the REVISION and the high word is the BUILD. Reading them naively gave
	// "9.3.51.12", which never matched a key offset.
	info := (*[52]byte)(out)
	w := func(off int) uint16 { return binary.LittleEndian.Uint16(info[off : off+2]) }
	return fmt.Sprintf("%d.%d.%d.%d", w(10), w(8), w(14), w(12))
}

// readProcessBytes copies exactly n bytes; a short read is an error because a
// truncated key is worse than no key.
func readProcessBytes(h uintptr, addr uintptr, n int) ([]byte, error) {
	buf := make([]byte, n)
	var got uintptr
	ret, _, _ := procReadProcessMemory.Call(h, addr, uintptr(unsafe.Pointer(&buf[0])), uintptr(n), uintptr(unsafe.Pointer(&got)))
	if ret == 0 || int(got) != n {
		return nil, fmt.Errorf("ReadProcessMemory at 0x%x failed", addr)
	}
	return buf, nil
}

// extractWeChatKey reads the master key from the live client. The RVA points at
// a pointer to the key, not at the key itself, so a version without an entry
// cannot be read by guessing a byte offset.
func extractWeChatKey() ([]byte, *weChatLive, error) {
	live, err := findWeChatProcess()
	if err != nil {
		return nil, nil, err
	}
	bias, ok := wechat3KeyBias[live.version]
	if !ok {
		return nil, live, fmt.Errorf("WeChat %s is not in the key-offset table (%d known builds)", live.version, len(wechat3KeyBias))
	}
	h, _, _ := procOpenProcess.Call(uintptr(processQueryInformation|processVMRead), 0, uintptr(live.pid))
	if h == 0 {
		return nil, live, fmt.Errorf("OpenProcess(%d) failed: run the agent as the WeChat user", live.pid)
	}
	defer procCloseHandle.Call(h)

	ptrBytes, err := readProcessBytes(h, live.base+uintptr(bias), 8)
	if err != nil {
		return nil, live, fmt.Errorf("read key pointer: %w", err)
	}
	keyAddr := uintptr(binary.LittleEndian.Uint64(ptrBytes))
	if keyAddr == 0 {
		return nil, live, fmt.Errorf("WeChat %s has no key yet (log in first)", live.version)
	}
	key, err := readProcessBytes(h, keyAddr, sqlKeyLen)
	if err != nil {
		return nil, live, fmt.Errorf("read key material: %w", err)
	}
	return key, live, nil
}

// wechatExtractKey adapts the Windows extractor to the platform-neutral
// orchestrator: the key only exists in a Windows client, so every other OS gets
// a stub that reports exactly that instead of failing obscurely.
func wechatExtractKey() ([]byte, string, error) {
	key, live, err := extractWeChatKey()
	if live != nil {
		if err != nil {
			return nil, live.version, err
		}
		return key, live.version, nil
	}
	return nil, "", err
}
