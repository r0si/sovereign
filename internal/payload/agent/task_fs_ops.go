package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Filesystem mutation handlers: mkdir / rename / chmod.
//
// These complement the existing ls/read/delete/download/upload set so common
// file operations no longer require shelling out. All paths are used exactly
// as supplied by the operator (the server-side task registry documents the
// parameters); errors are reported verbatim in res.Error.

// handleMkdir creates a directory, creating parent components as needed
// (os.MkdirAll semantics). command = directory path.
func handleMkdir(task Task, res *TaskResult) {
	dir := strings.TrimSpace(task.Command)
	if dir == "" {
		res.Error = "mkdir: directory path required"
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		res.Error = fmt.Sprintf("mkdir %s: %v", dir, err)
		return
	}
	res.Output = fmt.Sprintf("created directory %s", dir)
}

// handleRename renames or moves a file/directory. command = current path,
// data = new path. Rename across directories moves the entry; across
// filesystem boundaries Go returns EXDEV which is surfaced as an error.
func handleRename(task Task, res *TaskResult) {
	oldPath := strings.TrimSpace(task.Command)
	newPath := strings.TrimSpace(task.Data)
	if oldPath == "" || newPath == "" {
		res.Error = "rename: both current path (command) and new path (data) are required"
		return
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		res.Error = fmt.Sprintf("rename %s -> %s: %v", oldPath, newPath, err)
		return
	}
	res.Output = fmt.Sprintf("renamed %s to %s", oldPath, newPath)
}

// handleChmod changes file mode bits. command = path, data = octal mode.
// On POSIX the full mode applies; on Windows Go maps it to the read-only bit
// only — the task-type description states this so operators are not misled.
func handleChmod(task Task, res *TaskResult) {
	path := strings.TrimSpace(task.Command)
	modeStr := strings.TrimSpace(task.Data)
	if path == "" || modeStr == "" {
		res.Error = "chmod: path (command) and octal mode (data) are required"
		return
	}
	mode, err := strconv.ParseUint(strings.TrimPrefix(modeStr, "0o"), 8, 32)
	if err != nil {
		res.Error = fmt.Sprintf("chmod: invalid octal mode %q", modeStr)
		return
	}
	if err := os.Chmod(path, os.FileMode(mode)); err != nil {
		res.Error = fmt.Sprintf("chmod %s: %v", path, err)
		return
	}
	res.Output = fmt.Sprintf("set mode %s on %s", modeStr, path)
}

// timestompOptions is the parsed `data` payload for timestomp.
type timestompOptions struct {
	Reference string `json:"reference"`
	Mode      string `json:"mode"`
	Time      string `json:"time"`
}

// handleTimestomp rewrites a file's access and/or modification times. It is
// the anti-forensic counterpart to a drop: an artifact whose mtime matches its
// neighbours is far less conspicuous than one stamped at deployment time.
//
// Two sources, in priority order:
//   - reference: copy the reference file's atime/mtime (mode picks both/atime/
//     mtime). This is the usual case and needs no clock trust.
//   - time: an explicit RFC3339 instant applied to the selected fields.
//
// os.Chtimes is the portable primitive; on Windows it maps to the file's last
// access/write times, which is exactly what a timestamp check reads.
func handleTimestomp(task Task, res *TaskResult) {
	target := strings.TrimSpace(task.Command)
	if target == "" {
		res.Error = "timestomp: target path (command) is required"
		return
	}
	var opts timestompOptions
	if raw := strings.TrimSpace(task.Data); raw != "" {
		if err := json.Unmarshal([]byte(raw), &opts); err != nil {
			res.Error = fmt.Sprintf("timestomp: invalid data JSON: %v", err)
			return
		}
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		mode = "both"
	}
	if mode != "both" && mode != "atime" && mode != "mtime" {
		res.Error = fmt.Sprintf("timestomp: mode must be both, atime or mtime (got %q)", opts.Mode)
		return
	}

	// Current times are the fallback for the field the caller did not pick:
	// changing only mtime must not zero atime.
	info, err := os.Stat(target)
	if err != nil {
		res.Error = fmt.Sprintf("timestomp %s: %v", target, err)
		return
	}
	atime, mtime := info.ModTime(), info.ModTime()

	switch {
	case strings.TrimSpace(opts.Reference) != "":
		refInfo, err := os.Stat(strings.TrimSpace(opts.Reference))
		if err != nil {
			res.Error = fmt.Sprintf("timestomp: reference %s: %v", opts.Reference, err)
			return
		}
		atime, mtime = refInfo.ModTime(), refInfo.ModTime()
	case strings.TrimSpace(opts.Time) != "":
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(opts.Time))
		if err != nil {
			res.Error = fmt.Sprintf("timestomp: invalid time %q (want RFC3339): %v", opts.Time, err)
			return
		}
		atime, mtime = parsed, parsed
	default:
		res.Error = "timestomp: either data.reference or data.time is required"
		return
	}

	applyAt, applyMod := true, true
	switch mode {
	case "atime":
		applyMod = false
		mtime = info.ModTime()
	case "mtime":
		applyAt = false
		atime = info.ModTime()
	}
	if !applyAt {
		atime = info.ModTime()
	}
	if !applyMod {
		mtime = info.ModTime()
	}
	if err := os.Chtimes(target, atime, mtime); err != nil {
		res.Error = fmt.Sprintf("timestomp %s: %v", target, err)
		return
	}
	res.Output = fmt.Sprintf("set %s on %s (atime=%s mtime=%s)",
		mode, target, atime.UTC().Format(time.RFC3339), mtime.UTC().Format(time.RFC3339))
}
