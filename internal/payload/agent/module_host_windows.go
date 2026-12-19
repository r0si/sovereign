//go:build windows
// +build windows

package main

// Windows side of the resident plugin host. moduleHostLoad maps the image via
// the existing reflective loader (reflectDLL) — relocations, imports and
// DllMain are handled there — then records it in the in-memory registry and
// calls the requested entry export. The image stays mapped until
// moduleHostUnload or process exit; nothing is written to disk.
//
// The entry export is called with the same Win32-style convention as
// exec_module: (hinstDLL, fdwReason=DLL_PROCESS_ATTACH, lpReserved=args).
// Modules whose exports are plain `void Run(void)` are safe on x64 (the extra
// register arguments are simply ignored) and on x86 (stdcall pops its own
// arguments; cdecl callers tolerate extra stack arguments until return).

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

func hostModulePlatformSupported() error { return nil }

func moduleHostLoad(img []byte, export, args string) (string, error) {
	return moduleHostLoadWithSource(img, export, args, "", 0, 0)
}

// moduleHostLoadFile reads one operator-approved DLL from the configured
// plugin_host watch directory and maps it resident. The source metadata lets
// the watcher skip unchanged files and unload modules whose file disappeared.
func moduleHostLoadFile(path, export, args string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("module_load: stat %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("module_load: %s is not a regular file", path)
	}
	if info.Size() > hostModuleMaxImageBytes {
		return "", fmt.Errorf("module_load: %s exceeds %d bytes", path, hostModuleMaxImageBytes)
	}
	img, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("module_load: read %s: %w", path, err)
	}
	return moduleHostLoadWithSource(img, export, args, path, info.ModTime().UnixNano(), info.Size())
}

func moduleHostLoadWithSource(img []byte, export, args, sourcePath string, sourceModTime, sourceSize int64) (string, error) {
	hostArch, hostIs64 := hostModuleArch()
	if err := validateModuleImageForHost(img, export, hostArch, hostIs64); err != nil {
		return "", err
	}
	base, err := reflectDLL(img)
	if err != nil {
		return "", fmt.Errorf("module_load: reflective map failed: %w", err)
	}
	if base == 0 {
		return "", fmt.Errorf("module_load: mapped module base is null")
	}
	size, serr := imageSizeOfMappedPE(base)
	if serr != nil {
		size = 0 // best effort; unload still frees via the recorded hint
	}
	if _, rvaErr := hostExportRVAInMappedImage(base, export); rvaErr != nil {
		// The image mapped but the requested entry does not exist: free it and
		// report the resolution failure rather than leaving an unusable module.
		freeMappedImage(base, size)
		return "", fmt.Errorf("module_load: entry export: %w", rvaErr)
	}
	id := newHostModuleID()
	m := &hostModule{
		ID: id, Base: base, ImageSize: size, Entry: export, Arg: args,
		LoadedAt: time.Now(), Arch: hostArch,
		SourcePath: sourcePath, SourceModTime: sourceModTime, SourceSize: sourceSize,
	}
	if err := hostModuleInsert(m); err != nil {
		freeMappedImage(base, size)
		return "", err
	}
	// Call the entry export once so the module can initialise itself
	// (DLL_PROCESS_ATTACH). A non-zero Win32 last-error is reported as a note.
	ret, note, callErr := invokeMappedExport(base, export, base, 1, args)
	if callErr != nil {
		hostModuleRemove(id)
		freeMappedImage(base, size)
		return "", fmt.Errorf("module_load: entry call failed: %v", callErr)
	}
	out := fmt.Sprintf("module_load: id=%s loaded %d bytes at 0x%X (arch %s) entry=%s -> return 0x%X",
		id, len(img), base, hostArch, export, ret)
	if note != "" {
		out += " (" + note + ")"
	}
	return out, nil
}

func moduleHostCall(id, export, args string) (string, error) {
	hostModuleMu.Lock()
	m, ok := hostModules[id]
	if ok {
		m.Calls++
		mCopy := *m
		hostModuleMu.Unlock()
		return moduleHostCallWith(mCopy, export, args)
	}
	hostModuleMu.Unlock()
	return "", fmt.Errorf("module_call: no resident module with id %q (use module_list)", id)
}

func moduleHostCallWith(m hostModule, export, args string) (string, error) {
	if m.Base == 0 {
		return "", fmt.Errorf("module_call: module %s has no mapped base", m.ID)
	}
	if _, rvaErr := hostExportRVAInMappedImage(m.Base, export); rvaErr != nil {
		return "", fmt.Errorf("module_call: %v", rvaErr)
	}
	ret, note, callErr := invokeMappedExport(m.Base, export, m.Base, 0, args)
	if callErr != nil {
		return "", fmt.Errorf("module_call: %v", callErr)
	}
	out := fmt.Sprintf("module_call: id=%s export=%s -> return 0x%X", m.ID, export, ret)
	if note != "" {
		out += " (" + note + ")"
	}
	return out, nil
}

func moduleHostUnload(id string) (string, error) {
	m, ok := hostModuleRemove(id)
	if !ok {
		return "", fmt.Errorf("module_unload: no resident module with id %q (use module_list)", id)
	}
	// Give the module a chance to release its own resources: call the
	// conventional release export names if they exist. Missing exports are
	// normal and not an error.
	released := ""
	for _, release := range []string{"Release", "Unload", "Shutdown", "Free"} {
		if _, rvaErr := hostExportRVAInMappedImage(m.Base, release); rvaErr == nil {
			if _, _, callErr := invokeMappedExport(m.Base, release, m.Base, 2, ""); callErr == nil {
				released = release
				break
			}
		}
	}
	freeMappedImage(m.Base, m.ImageSize)
	out := fmt.Sprintf("module_unload: id=%s freed %d bytes at 0x%X", m.ID, m.ImageSize, m.Base)
	if released != "" {
		out += " (release export " + released + " called)"
	}
	return out, nil
}

func moduleHostListJSON() (string, error) {
	watchDir, watchErrors, lastScan := hostModuleWatchInfo()
	lastScanText := ""
	if !lastScan.IsZero() {
		lastScanText = lastScan.Format(time.RFC3339)
	}
	out, err := json.Marshal(struct {
		Modules       []hostModule `json:"modules"`
		Count         int          `json:"count"`
		Platform      string       `json:"platform"`
		WatchDir      string       `json:"watch_dir,omitempty"`
		WatchErrors   []string     `json:"watch_errors,omitempty"`
		WatchLastScan string       `json:"watch_last_scan,omitempty"`
	}{Modules: hostModuleList(), Count: hostModuleCount(), Platform: "windows",
		WatchDir: watchDir, WatchErrors: watchErrors, WatchLastScan: lastScanText})
	if err != nil {
		return "", fmt.Errorf("module_list: encode: %w", err)
	}
	return string(out), nil
}

// invokeMappedExport calls one export with (hinstDLL, reason, argsPtr). The
// args string travels as a NUL-terminated ANSI buffer and is passed as the
// third argument (lpReserved in DllMain convention).
func invokeMappedExport(base uintptr, export string, hinst uintptr, reason uintptr, args string) (ret uintptr, note string, err error) {
	rva, rerr := hostExportRVAInMappedImage(base, export)
	if rerr != nil {
		return 0, "", rerr
	}
	if rva == 0 {
		return 0, "", fmt.Errorf("export %q resolved to null", export)
	}
	target := base + uintptr(rva)
	var argsPtr uintptr
	var argBuf []byte
	if args != "" {
		argBuf = append([]byte(args), 0)
		argsPtr = uintptr(unsafe.Pointer(&argBuf[0]))
	}
	// Keep argBuf alive across the call.
	r, _, callErr := syscall.SyscallN(target, hinst, reason, argsPtr)
	runtime.KeepAlive(argBuf)
	note = ""
	if callErr != 0 && callErr != syscall.Errno(0) {
		note = "last-error " + callErr.Error()
	}
	return r, note, nil
}

// freeMappedImage releases the memory returned by reflectDLL.
func freeMappedImage(base, size uintptr) {
	if base == 0 {
		return
	}
	_ = size
	procVirtualFree.Call(base, 0, 0x00008000) // MEM_RELEASE
}

// imageSizeOfMappedPE reads the SizeOfImage field from the mapped image's
// optional header (best effort, used for reporting).
func imageSizeOfMappedPE(base uintptr) (uintptr, error) {
	if base == 0 {
		return 0, fmt.Errorf("null image base")
	}
	dos := (*imageDOSHeader)(unsafe.Pointer(base))
	if dos.eMagic != 0x5A4D {
		return 0, fmt.Errorf("mapped image has no MZ header")
	}
	nt := base + uintptr(dos.eLfanew)
	magic := *(*uint16)(unsafe.Pointer(nt + 24))
	if magic == 0x20B {
		oh := (*imageOptionalHeader64)(unsafe.Pointer(nt + 24))
		return uintptr(oh.sizeOfImage), nil
	}
	if magic == 0x10B {
		oh := (*imageOptionalHeader32)(unsafe.Pointer(nt + 24))
		return uintptr(oh.sizeOfImage), nil
	}
	return 0, fmt.Errorf("unknown optional header magic")
}
