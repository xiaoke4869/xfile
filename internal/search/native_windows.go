package search

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
)

const (
	queryJournal  = 0x900f4
	enumMFT       = 0x900b3
	readJournal   = 0x900bb
	metadataLimit = 1 << 20
)

// Only metadata operations on the one preselected local NTFS volume cross the
// privilege boundary. All paths published to search come from ordinary-user
// directory enumeration, which also retains every hard-link directory entry.
func startNative(ctx context.Context, root, excluded string, notify func(watchNotice)) (*nativeScanner, error) {
	volume, err := volumeRoot(root)
	if err != nil {
		return nil, err
	}
	if len(volume) != 3 || volume[1:] != `:\` {
		return nil, errors.New("NTFS 加速仅支持盘符卷；此目录使用普通扫描")
	}
	p, _ := windows.UTF16PtrFromString(volume)
	fs := make([]uint16, 32)
	if err = windows.GetVolumeInformation(p, nil, 0, nil, nil, nil, &fs[0], uint32(len(fs))); err != nil {
		return nil, err
	}
	if windows.UTF16ToString(fs) != "NTFS" {
		return nil, errors.New("此卷不是 NTFS，使用普通扫描")
	}
	helper, err := launchIndexer(ctx, volume[:2])
	if err != nil {
		return nil, err
	}
	stop := make(chan struct{})
	stopped := make(chan struct{})
	var applied atomic.Uint64
	var appliedJournal atomic.Uint64
	var armed atomic.Bool
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stop:
				return
			case <-ticker.C:
				if armed.Load() {
					j, e := helper.journal(ctx)
					if e != nil || j.Next != applied.Load() || j.ID != appliedJournal.Load() {
						notify(watchNotice{Paths: []string{""}})
					}
				}
			}
		}
	}()
	baseline := false
	mftDirs := map[uint64]usnRecord{}
	rootInfo, err := os.Stat(volume)
	if err != nil {
		helper.close()
		close(stop)
		return nil, err
	}
	volumeObject, err := pathObjectID(volume, rootInfo)
	if err != nil {
		helper.close()
		close(stop)
		return nil, err
	}
	ancestors := map[uint64]bool{}
	for p := root; ; p = filepath.Dir(p) {
		info, e := os.Stat(p)
		if e != nil {
			break
		}
		id, e := pathObjectID(p, info)
		if e != nil {
			break
		}
		ancestors[id] = true
		if filepath.Dir(p) == p {
			break
		}
	}
	var last scanResult
	var directoryNodes []node
	directories := map[uint64]string{}
	scanner := &nativeScanner{Close: func() { close(stop); helper.close(); <-stopped }}
	scanner.Scan = func(ctx context.Context, old *tree, dirty, direct []string, progress func(int)) (scanResult, error) {
		j, err := helper.journal(ctx)
		if err != nil {
			return scanResult{}, err
		}
		if !baseline && old != nil && j.valid(old.Journal, old.Checkpoint) {
			for i, n := range old.Nodes {
				if n.Flags&(flagDir|flagLink) == flagDir {
					parent := volumeObject
					if i > 0 {
						parent = old.Nodes[n.Parent].Object
					}
					mftDirs[n.Object] = usnRecord{Object: n.Object, Parent: parent, Name: n.Name, Attributes: 0x10}
				}
			}
			baseline = true
		}
		full := old == nil || len(dirty) == 0 && len(direct) == 0 || !j.valid(old.Journal, old.Checkpoint)
		// On an explicit full pass or journal gap, enumerate the whole MFT without a
		// retained-USN lower bound. MFT is a metadata baseline, never ACL authority.
		if full {
			if control, _ := ctx.Value(scanControlKey{}).(*scanControl); control != nil && control.scope != nil {
				control.scope(nil, nil)
			}
			mftDirs = map[uint64]usnRecord{}
			cursor := uint64(0)
			records := 0
			for {
				data, e := helper.call(ctx, 2, cursor, 0)
				if e != nil {
					return scanResult{}, e
				}
				if len(data) == 0 {
					break
				}
				if len(data) < 8 {
					return scanResult{}, errors.New("MFT 响应被截断")
				}
				next := binary.LittleEndian.Uint64(data)
				if next <= cursor {
					return scanResult{}, errors.New("MFT 游标未前进")
				}
				if e = parseUSN(data[8:], func(r usnRecord) error {
					if r.Attributes&0x10 != 0 {
						if len(mftDirs) >= maxNodes {
							return errors.New("MFT 目录过多")
						}
						mftDirs[r.Object] = r
					}
					records++
					if records > maxNodes*4 {
						return errors.New("MFT 记录过多")
					}
					return cancelled(ctx, records)
				}); e != nil {
					return scanResult{}, e
				}
				cursor = next
			}
			dirty, direct = nil, nil
		} else {
			paths := map[string]bool{}
			for _, p := range direct {
				if p != "" {
					paths[p] = true
				}
			}
			if len(directoryNodes) != len(old.Nodes) || len(directoryNodes) == 0 || &directoryNodes[0] != &old.Nodes[0] {
				directories = map[uint64]string{}
				for i, n := range old.Nodes {
					if err := cancelled(ctx, i); err != nil {
						return scanResult{}, err
					}
					if n.Flags&(flagDir|flagLink) == flagDir && n.Object != 0 {
						directories[n.Object] = old.path(root, uint32(i))
					}
				}
				directoryNodes = old.Nodes
			}
			resolveParent := func(id uint64) (string, bool) {
				if p, ok := directories[id]; ok {
					return p, true
				}
				parts := []string{}
				for depth := 0; depth < 1024; depth++ {
					if id == volumeObject {
						for a, b := 0, len(parts)-1; a < b; a, b = a+1, b-1 {
							parts[a], parts[b] = parts[b], parts[a]
						}
						return filepath.Join(append([]string{volume}, parts...)...), true
					}
					r, ok := mftDirs[id]
					if !ok || r.Parent == id {
						return "", false
					}
					parts = append(parts, r.Name)
					id = r.Parent
				}
				return "", false
			}
			cursor := old.Checkpoint
			for cursor < j.Next {
				data, e := helper.call(ctx, 3, cursor, j.ID)
				if e != nil {
					return scanResult{}, e
				}
				if len(data) < 8 {
					return scanResult{}, errors.New("USN 响应被截断")
				}
				next := binary.LittleEndian.Uint64(data)
				if next <= cursor {
					return scanResult{}, errors.New("USN 游标未前进")
				}
				if e = parseUSN(data[8:], func(r usnRecord) error {
					if r.USN >= j.Next {
						return nil
					}
					if ancestors[r.Object] && r.Reason&(0x200|0x800|0x1000|0x2000|0x8000|0x10000) != 0 {
						full = true
					}
					if p, ok := resolveParent(r.Parent); ok {
						itemPath := filepath.Join(p, r.Name)
						control, _ := ctx.Value(scanControlKey{}).(*scanControl)
						skipped := within(excluded, itemPath) || hiddenDirectory(itemPath, r.Attributes&0x10 != 0) || control != nil && control.skip != nil && (control.skip(p) || control.skip(itemPath))
						// Security/hard-link changes need broad validation, unless
						// they concern an excluded entry such as index.db or its WAL.
						if !skipped && (within(root, itemPath) || within(itemPath, root)) && r.Reason&(0x800|0x10000) != 0 {
							full = true
						}
						if !skipped && within(root, p) {
							paths[p] = true
							if control != nil && control.changedFiles != nil && r.Attributes&0x10 == 0 && r.Reason&(0x100|0x200|0x1000|0x2000) == 0 && len(control.changedFiles) < maxPendingPaths {
								control.changedFiles[itemPath] = true
							}
						} else if !skipped && within(itemPath, root) {
							full = true
						}
					}
					// Unknown parents lie outside the retained tree, or belong
					// to a new/moved subtree. Its attach record dirties a known
					// parent and ordinary enumeration discovers its descendants.
					if r.Attributes&0x10 != 0 {
						if r.Reason&0x200 != 0 {
							delete(mftDirs, r.Object)
						} else {
							mftDirs[r.Object] = r
						}
					}
					return ctx.Err()
				}); e != nil {
					return scanResult{}, e
				}
				cursor = next
				if full {
					break
				}
			}
			if full {
				dirty, direct = nil, nil
			} else {
				direct = direct[:0]
				for p := range paths {
					direct = append(direct, p)
				}
				pending := false
				if control, ok := ctx.Value(scanControlKey{}).(*scanControl); ok && control.store != nil {
					pending, err = control.store.hasPending(ctx, control.rootID)
					if err != nil {
						return scanResult{}, err
					}
				}
				if !pending && len(direct) == 0 && (len(dirty) == 0 || len(dirty) == 1 && dirty[0] == "") {
					copy := *old
					copy.Checkpoint = j.Next
					copy.Journal = j.ID
					last.Tree = &copy
					applied.Store(j.Next)
					appliedJournal.Store(j.ID)
					armed.Store(true)
					unchanged := last
					unchanged.Unchanged = true
					return unchanged, nil
				}
			}
		}
		// The native journal can expand the original dirty scope. Persist that
		// expanded frontier before enumerating so it also survives a restart.
		if control, _ := ctx.Value(scanControlKey{}).(*scanControl); control != nil && control.store != nil {
			if control.scope != nil {
				control.scope(dirty, direct)
			}
			control.complete, err = control.store.prepareChanges(ctx, Root{ID: control.rootID, Path: root}, dirty, direct, false)
			if err != nil {
				return scanResult{}, err
			}
		}
		result, err := scan(ctx, root, old, dirty, excluded, progress)
		if err != nil {
			return result, err
		}
		// j.Next was captured before reading disk. Concurrent changes remain in
		// the journal and are replayed next time, including changes during MFT IO.
		result.Tree.Journal = j.ID
		result.Tree.Checkpoint = j.Next
		baseline = true
		applied.Store(j.Next)
		appliedJournal.Store(j.ID)
		armed.Store(true)
		last = result
		return result, nil
	}
	return scanner, nil
}

func (h *indexerPipe) journal(ctx context.Context) (journalInfo, error) {
	b, err := h.call(ctx, 1, 0, 0)
	if err != nil {
		return journalInfo{}, err
	}
	if len(b) < 56 {
		return journalInfo{}, errors.New("USN 日志信息被截断")
	}
	j := journalInfo{ID: binary.LittleEndian.Uint64(b), First: binary.LittleEndian.Uint64(b[8:]), Next: binary.LittleEndian.Uint64(b[16:]), Lowest: binary.LittleEndian.Uint64(b[24:])}
	if j.ID == 0 || j.First > j.Next || j.Lowest > j.Next || j.Next > math.MaxInt64 {
		return journalInfo{}, errors.New("USN 日志范围无效")
	}
	return j, nil
}

func metadataRequest(volume windows.Handle, request []byte) ([]byte, uint32) {
	if !validMetadataRequest(request) {
		return nil, uint32(windows.ERROR_INVALID_PARAMETER)
	}
	for _, b := range request[1:8] {
		if b != 0 {
			return nil, uint32(windows.ERROR_INVALID_PARAMETER)
		}
	}
	a, b := binary.LittleEndian.Uint64(request[8:]), binary.LittleEndian.Uint64(request[16:])
	input := []byte(nil)
	code := uint32(queryJournal)
	switch request[0] {
	case 1:
		if a != 0 || b != 0 {
			return nil, uint32(windows.ERROR_INVALID_PARAMETER)
		}
	case 2:
		if b != 0 {
			return nil, uint32(windows.ERROR_INVALID_PARAMETER)
		}
		code = enumMFT
		input = make([]byte, 24)
		binary.LittleEndian.PutUint64(input, a)
		binary.LittleEndian.PutUint64(input[16:], math.MaxInt64)
	case 3:
		if a > math.MaxInt64 || b == 0 {
			return nil, uint32(windows.ERROR_INVALID_PARAMETER)
		}
		code = readJournal
		input = make([]byte, 40)
		binary.LittleEndian.PutUint64(input, a)
		// Rename/create/delete, security, basic attributes, hard links, reparse.
		binary.LittleEndian.PutUint32(input[8:], 0x100|0x200|0x800|0x1000|0x2000|0x8000|0x10000|0x100000)
		binary.LittleEndian.PutUint64(input[32:], b)
	}
	buf := make([]byte, metadataLimit)
	var n uint32
	var in *byte
	if len(input) > 0 {
		in = &input[0]
	}
	err := windows.DeviceIoControl(volume, code, in, uint32(len(input)), &buf[0], uint32(len(buf)), &n, nil)
	if err == windows.ERROR_HANDLE_EOF && request[0] == 2 {
		return nil, 0
	}
	if err != nil {
		if n, ok := err.(windows.Errno); ok {
			return nil, uint32(n)
		}
		return nil, uint32(windows.ERROR_GEN_FAILURE)
	}
	if n > uint32(len(buf)) {
		return nil, uint32(windows.ERROR_INVALID_DATA)
	}
	return buf[:n], 0
}

func helperVolume(drive string) (windows.Handle, error) {
	if len(drive) != 2 || drive[0] < 'A' || drive[0] > 'Z' || drive[1] != ':' {
		return windows.InvalidHandle, errors.New("无效的本地卷")
	}
	p, _ := windows.UTF16PtrFromString(drive + `\`)
	fs := make([]uint16, 32)
	if windows.GetDriveType(p) != windows.DRIVE_FIXED {
		return windows.InvalidHandle, errors.New("仅允许本地固定卷")
	}
	if err := windows.GetVolumeInformation(p, nil, 0, nil, nil, nil, &fs[0], uint32(len(fs))); err != nil {
		return windows.InvalidHandle, err
	}
	if windows.UTF16ToString(fs) != "NTFS" {
		return windows.InvalidHandle, errors.New("仅允许 NTFS 元数据")
	}
	p, _ = windows.UTF16PtrFromString(`\\.\` + drive)
	return windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
}

// processMatches verifies peer identity through a process handle, not a name
// supplied by the pipe peer. Both sides must run this same packaged executable.
func processMatches(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	b := make([]uint16, 32768)
	n := uint32(len(b))
	if err = windows.QueryFullProcessImageName(h, 0, &b[0], &n); err != nil {
		return err
	}
	peer, err := os.Stat(windows.UTF16ToString(b[:n]))
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	self, err := os.Stat(filepath.Clean(exe))
	if err != nil {
		return err
	}
	if !os.SameFile(peer, self) {
		return fmt.Errorf("索引进程身份不匹配")
	}
	return nil
}
