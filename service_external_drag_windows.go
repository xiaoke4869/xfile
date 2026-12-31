//go:build windows

package main

// This file implements the small part of OLE drag-and-drop needed to expose
// real filesystem entries as CF_HDROP data. The data object is read-only and
// advertises copy semantics, so XFile never mutates the source entries.

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

const (
	externalDragSOK              = 0
	externalDragSFalse           = 1
	externalDragENotImpl         = 0x80004001
	externalDragENoInterface     = 0x80004002
	externalDragEFail            = 0x80004005
	externalDragDVFormatEtc      = 0x80040064
	externalDragOleEAdviseNot    = 0x80040003
	externalDragDataSFormatSame  = 0x00040130
	externalDragDropSuccess      = 0x00040100
	externalDragDropCancel       = 0x00040101
	externalDragDefaultCursors   = 0x00040102
	externalDragDataDirectionGet = 1
	externalDragCFHDrop          = 15
	externalDragTYMEDHGlobal     = 1
	externalDragDVAspectContent  = 1
	externalDragMouseLeftButton  = 1
	externalDragGlobalMoveable   = 0x0002
	externalDragGlobalZeroInit   = 0x0040
)

var (
	externalDragOle32        = syscall.NewLazyDLL("ole32.dll")
	externalDragKernel32     = syscall.NewLazyDLL("kernel32.dll")
	externalDragDoDragDrop   = externalDragOle32.NewProc("DoDragDrop")
	externalDragOleInit      = externalDragOle32.NewProc("OleInitialize")
	externalDragOleUninit    = externalDragOle32.NewProc("OleUninitialize")
	externalDragGlobalAlloc  = externalDragKernel32.NewProc("GlobalAlloc")
	externalDragGlobalLock   = externalDragKernel32.NewProc("GlobalLock")
	externalDragGlobalUnlock = externalDragKernel32.NewProc("GlobalUnlock")
	externalDragGlobalFree   = externalDragKernel32.NewProc("GlobalFree")

	externalDragInitOnce    sync.Once
	externalDragRunning     atomicBool
	externalDragDataVtbl    [12]uintptr
	externalDragSourceVtbl  [5]uintptr
	externalDragEnumVtbl    [7]uintptr
	externalDragDataObjects = map[uintptr]*externalDragDataObject{}
	externalDragSources     = map[uintptr]*externalDragSource{}
	externalDragEnums       = map[uintptr]*externalDragFormatEnum{}
	externalDragObjectsMu   sync.Mutex

	externalDragIIDIUnknown      = externalDragGUIDFromString("00000000-0000-0000-c000-000000000046")
	externalDragIIDDataObject    = externalDragGUIDFromString("0000010e-0000-0000-c000-000000000046")
	externalDragIIDDropSource    = externalDragGUIDFromString("00000121-0000-0000-c000-000000000046")
	externalDragIIDEnumFormatEtc = externalDragGUIDFromString("00000103-0000-0000-c000-000000000046")
)

// atomicBool is kept local so the native bridge does not add another package
// dependency for one concurrency guard.
type atomicBool struct {
	mu    sync.Mutex
	value bool
}

func (b *atomicBool) CompareAndSwap(old, next bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.value != old {
		return false
	}
	b.value = next
	return true
}

type externalDragGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

func externalDragGUIDFromString(value string) externalDragGUID {
	compact := strings.ReplaceAll(value, "-", "")
	raw, _ := hex.DecodeString(compact)
	return externalDragGUID{
		Data1: binary.BigEndian.Uint32(raw[0:4]),
		Data2: binary.BigEndian.Uint16(raw[4:6]),
		Data3: binary.BigEndian.Uint16(raw[6:8]),
		Data4: [8]byte{raw[8], raw[9], raw[10], raw[11], raw[12], raw[13], raw[14], raw[15]},
	}
}

type externalDragFormatEtc struct {
	Format uint16
	Device uintptr
	Aspect uint32
	Index  int32
	Tymed  uint32
}

type externalDragStgMedium struct {
	Tymed         uint32
	Handle        uintptr
	UnkForRelease uintptr
}

type externalDragDataObject struct {
	vtbl  *[12]uintptr
	refs  int32
	paths []string
}

type externalDragSource struct {
	vtbl *[5]uintptr
	refs int32
}

type externalDragFormatEnum struct {
	vtbl *[7]uintptr
	refs int32
	n    int
}

func initializeExternalDragCallbacks() {
	externalDragInitOnce.Do(func() {
		externalDragDataVtbl = [12]uintptr{
			syscall.NewCallback(func(this, riid, out uintptr) uintptr {
				return externalDragQuery(this, riid, out, externalDragIIDDataObject)
			}),
			syscall.NewCallback(func(this uintptr) uintptr {
				externalDragObjectsMu.Lock()
				defer externalDragObjectsMu.Unlock()
				d := externalDragDataObjects[this]
				if d == nil {
					return 0
				}
				d.refs++
				return uintptr(d.refs)
			}),
			syscall.NewCallback(func(this uintptr) uintptr {
				return externalDragReleaseData(this)
			}),
			syscall.NewCallback(func(this, format, medium uintptr) uintptr {
				externalDragObjectsMu.Lock()
				d := externalDragDataObjects[this]
				externalDragObjectsMu.Unlock()
				if d == nil {
					return externalDragEFail
				}
				f := *(*externalDragFormatEtc)(unsafe.Pointer(format))
				*(*externalDragStgMedium)(unsafe.Pointer(medium)) = externalDragStgMedium{}
				if !externalDragValidFormat(f) {
					return externalDragDVFormatEtc
				}
				h := externalDragGlobalData(externalDragHDropBytes(d.paths))
				if h == 0 {
					return externalDragEFail
				}
				*(*externalDragStgMedium)(unsafe.Pointer(medium)) = externalDragStgMedium{Tymed: externalDragTYMEDHGlobal, Handle: h}
				return externalDragSOK
			}),
			syscall.NewCallback(func(this, format, medium uintptr) uintptr { return externalDragENotImpl }),
			syscall.NewCallback(func(this, format uintptr) uintptr {
				f := *(*externalDragFormatEtc)(unsafe.Pointer(format))
				if externalDragValidFormat(f) {
					return externalDragSOK
				}
				return externalDragDVFormatEtc
			}),
			syscall.NewCallback(func(this, input, output uintptr) uintptr {
				if input == 0 || output == 0 {
					return externalDragEFail
				}
				*(*externalDragFormatEtc)(unsafe.Pointer(output)) = *(*externalDragFormatEtc)(unsafe.Pointer(input))
				(*externalDragFormatEtc)(unsafe.Pointer(output)).Device = 0
				return externalDragDataSFormatSame
			}),
			syscall.NewCallback(func(this, format, medium, owned uintptr) uintptr { return externalDragENotImpl }),
			syscall.NewCallback(func(this, direction, output uintptr) uintptr {
				if output == 0 || direction != externalDragDataDirectionGet {
					return externalDragENotImpl
				}
				*(*uintptr)(unsafe.Pointer(output)) = externalDragNewFormatEnum()
				return externalDragSOK
			}),
			syscall.NewCallback(func(this, format, flags, sink, connection uintptr) uintptr { return externalDragOleEAdviseNot }),
			syscall.NewCallback(func(this, connection uintptr) uintptr { return externalDragENotImpl }),
			syscall.NewCallback(func(this, connection uintptr) uintptr { return externalDragENotImpl }),
		}
		externalDragSourceVtbl = [5]uintptr{
			syscall.NewCallback(func(this, riid, out uintptr) uintptr {
				return externalDragQuery(this, riid, out, externalDragIIDDropSource)
			}),
			syscall.NewCallback(func(this uintptr) uintptr {
				externalDragObjectsMu.Lock()
				defer externalDragObjectsMu.Unlock()
				s := externalDragSources[this]
				if s == nil {
					return 0
				}
				s.refs++
				return uintptr(s.refs)
			}),
			syscall.NewCallback(func(this uintptr) uintptr {
				return externalDragReleaseSource(this)
			}),
			syscall.NewCallback(func(this, escape, keyState uintptr) uintptr {
				if escape != 0 || keyState&externalDragMouseLeftButton == 0 {
					return externalDragDropCancelOrSuccess(escape, keyState)
				}
				return externalDragSOK
			}),
			syscall.NewCallback(func(this, effect uintptr) uintptr { return externalDragDefaultCursors }),
		}
		externalDragEnumVtbl = [7]uintptr{
			syscall.NewCallback(func(this, riid, out uintptr) uintptr {
				return externalDragQuery(this, riid, out, externalDragIIDEnumFormatEtc)
			}),
			syscall.NewCallback(func(this uintptr) uintptr {
				externalDragObjectsMu.Lock()
				defer externalDragObjectsMu.Unlock()
				e := externalDragEnums[this]
				if e == nil {
					return 0
				}
				e.refs++
				return uintptr(e.refs)
			}),
			syscall.NewCallback(func(this uintptr) uintptr { return externalDragReleaseEnum(this) }),
			syscall.NewCallback(func(this, count, output, fetched uintptr) uintptr {
				externalDragObjectsMu.Lock()
				e := externalDragEnums[this]
				if e == nil {
					externalDragObjectsMu.Unlock()
					return externalDragEFail
				}
				if count == 0 || output == 0 || e.n > 0 {
					externalDragObjectsMu.Unlock()
					if fetched != 0 {
						*(*uint32)(unsafe.Pointer(fetched)) = 0
					}
					return externalDragSFalse
				}
				e.n++
				externalDragObjectsMu.Unlock()
				*(*externalDragFormatEtc)(unsafe.Pointer(output)) = externalDragHDropFormat()
				if fetched != 0 {
					*(*uint32)(unsafe.Pointer(fetched)) = 1
				}
				if count == 1 {
					return externalDragSOK
				}
				return externalDragSFalse
			}),
			syscall.NewCallback(func(this, count uintptr) uintptr {
				externalDragObjectsMu.Lock()
				if e := externalDragEnums[this]; e != nil {
					e.n++
				}
				externalDragObjectsMu.Unlock()
				return externalDragSFalse
			}),
			syscall.NewCallback(func(this uintptr) uintptr {
				externalDragObjectsMu.Lock()
				if e := externalDragEnums[this]; e != nil {
					e.n = 0
				}
				externalDragObjectsMu.Unlock()
				return externalDragSOK
			}),
			syscall.NewCallback(func(this, output uintptr) uintptr {
				if output == 0 {
					return externalDragEFail
				}
				externalDragObjectsMu.Lock()
				e := externalDragEnums[this]
				if e == nil {
					externalDragObjectsMu.Unlock()
					return externalDragEFail
				}
				clone := &externalDragFormatEnum{vtbl: &externalDragEnumVtbl, refs: 1, n: e.n}
				p := uintptr(unsafe.Pointer(clone))
				externalDragEnums[p] = clone
				externalDragObjectsMu.Unlock()
				*(*uintptr)(unsafe.Pointer(output)) = p
				return externalDragSOK
			}),
		}
	})
}

func externalDragQuery(this, riid, out uintptr, supported externalDragGUID) uintptr {
	if out == 0 || riid == 0 {
		return externalDragEFail
	}
	*(*uintptr)(unsafe.Pointer(out)) = 0
	requested := *(*externalDragGUID)(unsafe.Pointer(riid))
	if requested != externalDragIIDIUnknown && requested != supported {
		return externalDragENoInterface
	}
	*(*uintptr)(unsafe.Pointer(out)) = this
	externalDragAddRef(this, supported == externalDragIIDDataObject)
	return externalDragSOK
}

func externalDragAddRef(this uintptr, data bool) {
	externalDragObjectsMu.Lock()
	defer externalDragObjectsMu.Unlock()
	if data {
		if d := externalDragDataObjects[this]; d != nil {
			d.refs++
		}
	} else if s := externalDragSources[this]; s != nil {
		s.refs++
	} else if e := externalDragEnums[this]; e != nil {
		e.refs++
	}
}

func externalDragReleaseData(this uintptr) uintptr {
	externalDragObjectsMu.Lock()
	defer externalDragObjectsMu.Unlock()
	d := externalDragDataObjects[this]
	if d == nil {
		return 0
	}
	d.refs--
	if d.refs <= 0 {
		delete(externalDragDataObjects, this)
		return 0
	}
	return uintptr(d.refs)
}

func externalDragReleaseSource(this uintptr) uintptr {
	externalDragObjectsMu.Lock()
	defer externalDragObjectsMu.Unlock()
	s := externalDragSources[this]
	if s == nil {
		return 0
	}
	s.refs--
	if s.refs <= 0 {
		delete(externalDragSources, this)
		return 0
	}
	return uintptr(s.refs)
}

func externalDragReleaseEnum(this uintptr) uintptr {
	externalDragObjectsMu.Lock()
	defer externalDragObjectsMu.Unlock()
	e := externalDragEnums[this]
	if e == nil {
		return 0
	}
	e.refs--
	if e.refs <= 0 {
		delete(externalDragEnums, this)
		return 0
	}
	return uintptr(e.refs)
}

func externalDragValidFormat(f externalDragFormatEtc) bool {
	return f.Format == externalDragCFHDrop && f.Aspect == externalDragDVAspectContent && f.Index == -1 && f.Tymed&externalDragTYMEDHGlobal != 0
}

func externalDragHDropFormat() externalDragFormatEtc {
	return externalDragFormatEtc{Format: externalDragCFHDrop, Aspect: externalDragDVAspectContent, Index: -1, Tymed: externalDragTYMEDHGlobal}
}

func externalDragNewFormatEnum() uintptr {
	e := &externalDragFormatEnum{vtbl: &externalDragEnumVtbl, refs: 1}
	p := uintptr(unsafe.Pointer(e))
	externalDragObjectsMu.Lock()
	externalDragEnums[p] = e
	externalDragObjectsMu.Unlock()
	return p
}

func externalDragHDropBytes(paths []string) []byte {
	units := make([]uint16, 0, len(paths)*32)
	for _, path := range paths {
		units = append(units, utf16.Encode([]rune(path))...)
		units = append(units, 0)
	}
	units = append(units, 0)
	b := make([]byte, 20+len(units)*2)
	binary.LittleEndian.PutUint32(b[0:4], 20)
	binary.LittleEndian.PutUint32(b[16:20], 1)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(b[20+i*2:], unit)
	}
	return b
}

func externalDragGlobalData(data []byte) uintptr {
	h, _, _ := externalDragGlobalAlloc.Call(externalDragGlobalMoveable|externalDragGlobalZeroInit, uintptr(max(len(data), 1)))
	if h == 0 {
		return 0
	}
	p, _, _ := externalDragGlobalLock.Call(h)
	if p == 0 {
		externalDragGlobalFree.Call(h)
		return 0
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(p)), len(data)), data)
	externalDragGlobalUnlock.Call(h)
	return h
}

func externalDragComCall(obj uintptr, index int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Add(unsafe.Pointer(vtbl), index*int(unsafe.Sizeof(uintptr(0)))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func externalDragReleaseCOM(obj uintptr) {
	if obj != 0 {
		externalDragComCall(obj, 2)
	}
}

func externalDragDropCancelOrSuccess(escape, keyState uintptr) uintptr {
	if escape != 0 {
		return externalDragDropCancel
	}
	if keyState&externalDragMouseLeftButton == 0 {
		return externalDragDropSuccess
	}
	return externalDragSOK
}

func startNativeFileDrag(_ unsafe.Pointer, paths []string) error {
	if len(paths) == 0 {
		return errors.New("没有可拖动的文件")
	}
	if !externalDragRunning.CompareAndSwap(false, true) {
		return errors.New("已有文件正在拖动")
	}
	defer externalDragRunning.CompareAndSwap(true, false)
	initializeExternalDragCallbacks()

	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		initialized, _, _ := externalDragOleInit.Call(0)
		if int32(uint32(initialized)) < 0 {
			done <- fmt.Errorf("无法初始化 Windows 文件拖动（HRESULT %#08x）", uint32(initialized))
			return
		}
		defer externalDragOleUninit.Call()

		data := &externalDragDataObject{vtbl: &externalDragDataVtbl, refs: 1, paths: append([]string(nil), paths...)}
		source := &externalDragSource{vtbl: &externalDragSourceVtbl, refs: 1}
		dataPtr := uintptr(unsafe.Pointer(data))
		sourcePtr := uintptr(unsafe.Pointer(source))
		externalDragObjectsMu.Lock()
		externalDragDataObjects[dataPtr] = data
		externalDragSources[sourcePtr] = source
		externalDragObjectsMu.Unlock()
		defer func() {
			externalDragReleaseCOM(sourcePtr)
			externalDragReleaseCOM(dataPtr)
		}()

		var effect uint32
		hr, _, _ := externalDragDoDragDrop.Call(dataPtr, sourcePtr, 1, uintptr(unsafe.Pointer(&effect)))
		if hr == externalDragSOK || hr == externalDragDropSuccess || hr == externalDragDropCancel {
			done <- nil
			return
		}
		done <- fmt.Errorf("系统文件拖动失败（HRESULT %#08x）", uint32(hr))
	}()
	return <-done
}
