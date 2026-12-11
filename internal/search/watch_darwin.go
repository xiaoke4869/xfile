//go:build darwin && cgo

package search

/*
#cgo LDFLAGS: -framework CoreServices -framework CoreFoundation
#include <stdlib.h>
#include "watch_darwin.h"
*/
import "C"

import (
	"context"
	"errors"
	"path/filepath"
	"runtime/cgo"
	"strings"
	"unsafe"
)

type darwinWatch struct {
	root, nativeRoot, mount string
	notify                  func(watchNotice)
}

//export xf_go_event
func xf_go_event(handle C.uintptr_t, path *C.char, id C.uint64_t, flags C.uint32_t) {
	w := cgo.Handle(handle).Value().(darwinWatch)
	p := filepath.Join(w.mount, C.GoString(path))
	if within(w.nativeRoot, p) {
		if rel, err := filepath.Rel(w.nativeRoot, p); err == nil {
			p = filepath.Join(w.root, rel)
		}
	}
	f := uint32(flags)
	if f&0x10 != 0 {
		return
	} // HistoryDone is a stream marker, not a changed directory.
	full := f&(0x2|0x4|0x8|0x20|0x40|0x80) != 0 // dropped, wrapped, root/mount changes
	if !within(w.root, p) {
		full = true
		p = w.root
	}
	n := darwinNotice(w.root, p, uint64(id), f)
	n.Full = n.Full || full
	if f&(0x8|0x20|0x40|0x80) != 0 {
		n.Err = errors.New("监控目录或挂载点发生变化，正在恢复监控")
	}
	w.notify(n)
}

// File events identify an immediate directory listing. Only coverage loss,
// coalesced subtrees and directory metadata/security require recursion.
func darwinNotice(root, p string, id uint64, flags uint32) watchNotice {
	n := watchNotice{Checkpoint: id}
	if flags&1 != 0 || flags&(0x10000|0x20000|0x40000|0x80000) == 0 {
		n.Paths = []string{p}
		return n
	}
	parent := filepath.Dir(p)
	if !within(root, parent) {
		parent = root
	}
	n.Direct = []string{parent}
	// A delayed create/rename event can already be included in the baseline.
	// Those are reported from listing differences, not existence alone.
	if flags&0x10000 != 0 && flags&(0x100|0x200|0x800) == 0 {
		n.Files = []string{p}
	}
	if flags&0x20000 != 0 { // ItemIsDir
		n.Direct = append(n.Direct, p)
		if flags&(0x400|0x4000|0x8000) != 0 {
			n.Paths = []string{p}
		}
	}
	return n
}

func watchRoot(ctx context.Context, path string, old *tree, notify func(watchNotice)) (watchState, error) {
	state := watchState{Mode: "scan"}
	nativePath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return state, err
	}
	var fs syscallStatfs
	mount, err := darwinMount(nativePath, &fs)
	if err != nil {
		return state, err
	}
	p := C.CString(nativePath)
	defer C.free(unsafe.Pointer(p))
	uuid := make([]byte, 37)
	var checkpoint C.uint64_t
	if C.xf_watch_identity(p, (*C.char)(unsafe.Pointer(&uuid[0])), &checkpoint) != 0 {
		state.Identity = C.GoString((*C.char)(unsafe.Pointer(&uuid[0])))
		state.Checkpoint = uint64(checkpoint)
	}
	if old != nil && state.Identity != "" && old.WatchID == state.Identity && old.Checkpoint > 0 {
		state.Resumed = true
		state.Checkpoint = old.Checkpoint
	}
	h := cgo.NewHandle(darwinWatch{path, nativePath, mount, notify})
	w := C.xf_watch_start(p, C.uint64_t(state.Checkpoint), C.uintptr_t(h))
	if w == nil {
		h.Delete()
		return watchState{Mode: "scan"}, errors.New("无法启动 FSEvents")
	}
	stopped := make(chan struct{})
	state.Stopped = stopped
	go func() { defer close(stopped); <-ctx.Done(); C.xf_watch_stop(w); h.Delete() }()
	state.Mode = "fsevents"
	return state, nil
}

// Keep native mount path decoding in one place. Firmlink paths such as /Users
// are relative to the data device even though its mount path is elsewhere.
func darwinMount(path string, fs *syscallStatfs) (string, error) {
	if err := statfsPath(path, fs); err != nil {
		return "", err
	}
	mount := mountName(fs)
	if strings.HasPrefix(mount, "/System/Volumes/Data") && !strings.HasPrefix(path, mount) {
		return "/", nil
	}
	return mount, nil
}
