//go:build linux || windows || darwin
// +build linux windows darwin

package main

import (
	"encoding/binary"
	"fmt"
	"runtime"
)

// exec_module_contract.go — pre-flight validation of a runtime module before
// any memory is allocated for it. Pure byte parsing (no Windows APIs), so the
// same checks are exercised on every platform and an operator gets a precise
// refusal instead of a crash inside the agent process.
//
// Checks, in order:
//  1. The image is a valid PE with a machine type this build can execute.
//  2. The requested export exists by name in the file image.
//  3. The export is not a forwarder and its RVA lies inside a mapped section
//     with raw data (FindExportRVA already refuses forwarders and uninitialised
//     tails; the section check rejects an RVA past the end of the image).

// peImageArch maps a COFF machine value to the Go arch name the agent reports.
func peImageArch(machine uint16) (string, bool) {
	switch machine {
	case 0x8664:
		return "amd64", true
	case 0x14c:
		return "386", true
	case 0xaa64:
		return "arm64", true
	default:
		return "", false
	}
}

// peMachineFromImage reads the COFF machine and optional-header magic from a
// PE file image. It refuses truncated headers and non-PE/exe images.
func peMachineFromImage(image []byte) (machine uint16, is64 bool, err error) {
	if len(image) < 0x40 {
		return 0, false, &ErrNotPE{Reason: "image is too short to hold a DOS header"}
	}
	if binary.LittleEndian.Uint16(image[0:2]) != dosHeaderSignature {
		return 0, false, &ErrNotPE{Reason: "missing MZ signature"}
	}
	lfanew := int64(binary.LittleEndian.Uint32(image[dosLfanewOffset : dosLfanewOffset+4]))
	if lfanew <= 0 || lfanew+24 > int64(len(image)) {
		return 0, false, &ErrNotPE{Reason: "e_lfanew points outside the image"}
	}
	if binary.LittleEndian.Uint32(image[lfanew:lfanew+4]) != peSignature {
		return 0, false, &ErrNotPE{Reason: "missing PE signature"}
	}
	coff := lfanew + 4
	machine = binary.LittleEndian.Uint16(image[coff : coff+2])
	optionalSize := int(binary.LittleEndian.Uint16(image[coff+16 : coff+18]))
	optional := coff + 20
	if optionalSize < 2 || optional+int64(optionalSize) > int64(len(image)) {
		return 0, false, &ErrNotPE{Reason: "optional header is missing or unreadable"}
	}
	switch binary.LittleEndian.Uint16(image[optional : optional+2]) {
	case pe32PlusMagic:
		return machine, true, nil
	case pe32Magic:
		return machine, false, nil
	default:
		return 0, false, &ErrNotPE{Reason: "unknown optional header magic"}
	}
}

// validateModuleImageForHost performs the static checks shared by all hosts.
// hostArch is the GOARCH of the process that would map the image; exec_module
// executes code inside the agent process, so a DLL of another architecture
// must be refused before mapping.
func validateModuleImageForHost(img []byte, export, hostArch string, hostIs64 bool) error {
	if len(export) == 0 || len(export) > maxExportNameLen {
		return fmt.Errorf("exec_module: invalid export name length")
	}
	machine, is64, err := peMachineFromImage(img)
	if err != nil {
		return fmt.Errorf("exec_module: %w", err)
	}
	arch, known := peImageArch(machine)
	if !known {
		return fmt.Errorf("exec_module: unsupported PE machine type 0x%04x", machine)
	}
	if arch != hostArch {
		return fmt.Errorf("exec_module: module is %s but this agent is %s", arch, hostArch)
	}
	if is64 != hostIs64 {
		return fmt.Errorf("exec_module: module bitness does not match the agent process")
	}
	rva, err := FindExportRVA(img, export)
	if err != nil {
		return fmt.Errorf("exec_module: %w", err)
	}
	if rva == 0 {
		return fmt.Errorf("exec_module: export %q resolves to a null RVA", export)
	}
	return nil
}

// hostModuleArch returns the arch and pointer width matches for this process.
func hostModuleArch() (string, bool) {
	return runtime.GOARCH, runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"
}
