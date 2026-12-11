package search

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const indexerFlag = "--xfile-name-indexer"
const pipePrefix = `\\.\pipe\xfile-names-`

type shellExecuteInfo struct {
	Size, Mask                        uint32
	Window                            windows.Handle
	Verb, File, Parameters, Directory *uint16
	Show                              int32
	Instance                          windows.Handle
	IDList                            uintptr
	Class                             *uint16
	ClassKey                          windows.Handle
	HotKey                            uint32
	Icon                              windows.Handle
	Process                           windows.Handle
}
type indexerPipe struct {
	mu            sync.Mutex
	closed        bool
	pipe, process windows.Handle
	stop, stopped chan struct{}
}

func launchIndexer(ctx context.Context, drive string) (*indexerPipe, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	// First-instance, local-only pipe. No Everyone/Authenticated Users ACE and no
	// inherited handle; allow only this user, administrators and LocalSystem.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")(A;;GA;;;BA)(A;;GA;;;SY)")
	if err != nil {
		return nil, err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	nonce := token()
	name, _ := windows.UTF16PtrFromString(pipePrefix + nonce)
	h, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, windows.PIPE_REJECT_REMOTE_CLIENTS, 1, metadataLimit+8, 24, 0, &sa)
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	file, _ := windows.UTF16PtrFromString(exe)
	verb, _ := windows.UTF16PtrFromString("runas")
	// Every argument after the fixed flag has a restricted ASCII grammar.
	args, _ := windows.UTF16PtrFromString(fmt.Sprintf("%s %s %s %d", indexerFlag, strings.ToUpper(drive), nonce, os.Getpid()))
	info := shellExecuteInfo{Mask: 0x40 | 0x100, Verb: verb, File: file, Parameters: args, Show: 0}
	info.Size = uint32(unsafe.Sizeof(info))
	shell := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	r, _, callErr := shell.Call(uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		windows.CloseHandle(h)
		return nil, fmt.Errorf("NTFS 授权未完成，使用普通扫描：%w", callErr)
	}
	if info.Process == 0 {
		windows.CloseHandle(h)
		return nil, errors.New("未取得索引辅助进程句柄")
	}
	helper := &indexerPipe{pipe: h, process: info.Process, stop: make(chan struct{}), stopped: make(chan struct{})}
	go func() {
		defer close(helper.stopped)
		select {
		case <-ctx.Done():
			_ = windows.TerminateProcess(info.Process, 0)
			_ = windows.CancelIoEx(h, nil)
		case <-helper.stop:
		}
	}()
	connectCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err = pipeOperation(connectCtx, h, func(ov *windows.Overlapped) (uint32, error) { return 0, windows.ConnectNamedPipe(h, ov) })
	if err != nil && err != windows.ERROR_PIPE_CONNECTED {
		helper.close()
		return nil, err
	}
	var pid uint32
	if err = windows.GetNamedPipeClientProcessId(h, &pid); err == nil {
		expected, e := windows.GetProcessId(info.Process)
		if e != nil {
			err = e
		} else if pid != expected {
			err = errors.New("索引管道进程不匹配")
		} else {
			err = processMatches(pid)
		}
	}
	if err != nil {
		helper.close()
		return nil, err
	}
	return helper, nil
}

func (h *indexerPipe) close() {
	close(h.stop)
	<-h.stopped
	_ = windows.CancelIoEx(h.pipe, nil)
	_ = windows.TerminateProcess(h.process, 0)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	windows.CloseHandle(h.pipe)
	windows.CloseHandle(h.process)
}

func pipeOperation(ctx context.Context, h windows.Handle, start func(*windows.Overlapped) (uint32, error)) (uint32, error) {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(event)
	ov := windows.Overlapped{HEvent: event}
	n, err := start(&ov)
	if err != windows.ERROR_IO_PENDING {
		return n, err
	}
	for {
		if ctx.Err() != nil {
			_ = windows.CancelIoEx(h, &ov)
			_ = windows.GetOverlappedResult(h, &ov, &n, true)
			return 0, ctx.Err()
		}
		s, e := windows.WaitForSingleObject(event, 100)
		if e != nil {
			_ = windows.CancelIoEx(h, &ov)
			_ = windows.GetOverlappedResult(h, &ov, &n, true)
			return 0, e
		}
		if s == windows.WAIT_OBJECT_0 {
			err = windows.GetOverlappedResult(h, &ov, &n, false)
			return n, err
		}
	}
}

func pipeBytes(ctx context.Context, h windows.Handle, b []byte, write bool) error {
	for len(b) > 0 {
		var done uint32
		n, err := pipeOperation(ctx, h, func(ov *windows.Overlapped) (uint32, error) {
			var err error
			if write {
				err = windows.WriteFile(h, b, &done, ov)
			} else {
				err = windows.ReadFile(h, b, &done, ov)
			}
			return done, err
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
		b = b[n:]
	}
	return nil
}

func (h *indexerPipe) call(ctx context.Context, op byte, a, b uint64) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrCancelled
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req := make([]byte, 24)
	req[0] = op
	binary.LittleEndian.PutUint64(req[8:], a)
	binary.LittleEndian.PutUint64(req[16:], b)
	if err := pipeBytes(ctx, h.pipe, req, true); err != nil {
		return nil, err
	}
	header := make([]byte, 8)
	if err := pipeBytes(ctx, h.pipe, header, false); err != nil {
		return nil, err
	}
	status, n, err := metadataResponseSize(header)
	if err != nil {
		return nil, err
	}
	if status != 0 {
		return nil, windows.Errno(status)
	}
	data := make([]byte, int(n))
	if err := pipeBytes(ctx, h.pipe, data, false); err != nil {
		return nil, err
	}
	return data, nil
}

// RunIndexer dispatches before Wails/log/UI startup. Invalid helper invocations
// exit without opening a UI. The helper cannot accept a path, file read or write.
func RunIndexer(args []string) (bool, int) {
	if len(args) == 0 || args[0] != indexerFlag {
		return false, 0
	}
	if len(args) != 4 {
		return true, 2
	}
	nonce, err := hex.DecodeString(args[2])
	if err != nil || len(nonce) != 16 || hex.EncodeToString(nonce) != args[2] {
		return true, 2
	}
	pid, err := strconv.ParseUint(args[3], 10, 32)
	if err != nil || pid == 0 || uint32(pid) == windows.GetCurrentProcessId() {
		return true, 2
	}
	if err = processMatches(uint32(pid)); err != nil {
		return true, 3
	}
	volume, err := helperVolume(args[1])
	if err != nil {
		return true, 4
	}
	defer windows.CloseHandle(volume)
	name, _ := windows.UTF16PtrFromString(pipePrefix + args[2])
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
	if err != nil {
		return true, 5
	}
	var server uint32
	if err = windows.GetNamedPipeServerProcessId(h, &server); err != nil || server != uint32(pid) {
		windows.CloseHandle(h)
		return true, 6
	}
	f := os.NewFile(uintptr(h), "xfile-indexer-pipe")
	if f == nil {
		windows.CloseHandle(h)
		return true, 5
	}
	defer f.Close()
	// Parent death closes the sole pipe server. Every request is fixed length;
	// EOF or invalid operations terminate this privileged process immediately.
	for {
		request := make([]byte, 24)
		if _, err = io.ReadFull(f, request); err != nil {
			return true, 0
		}
		data, status := metadataRequest(volume, request)
		header := make([]byte, 8)
		binary.LittleEndian.PutUint32(header, status)
		binary.LittleEndian.PutUint32(header[4:], uint32(len(data)))
		if _, err = f.Write(header); err != nil {
			return true, 0
		}
		if len(data) > 0 {
			if _, err = f.Write(data); err != nil {
				return true, 0
			}
		}
		if status == uint32(windows.ERROR_INVALID_PARAMETER) {
			return true, 7
		}
	}
}
