//go:build darwin && cgo

package search

/*
#include <sys/attr.h>
#include <sys/stat.h>
#include <sys/mount.h>
#include <unistd.h>
#include <errno.h>
#include <string.h>
#include <stdlib.h>
#include <uuid/uuid.h>

static int xf_directory_batch(int fd, void *buf, size_t cap, int sizes, int *err) {
    struct attrlist attrs = {0};
    attrs.bitmapcount = ATTR_BIT_MAP_COUNT;
    attrs.commonattr = ATTR_CMN_RETURNED_ATTRS | ATTR_CMN_NAME | ATTR_CMN_OBJTYPE | ATTR_CMN_FLAGS | ATTR_CMN_FILEID;
    if (sizes) {
        attrs.commonattr |= ATTR_CMN_MODTIME;
        attrs.fileattr = ATTR_FILE_DATALENGTH;
    }
    int count = getattrlistbulk(fd, &attrs, buf, cap, FSOPT_PACK_INVAL_ATTRS);
    *err = count < 0 ? errno : 0;
    return count;
}
static int xf_volume_id(const char *path, char *out) {
    struct attrlist attrs = {0};
    attrs.bitmapcount = ATTR_BIT_MAP_COUNT;
    attrs.volattr = ATTR_VOL_INFO | ATTR_VOL_UUID;
    struct { uint32_t length; uuid_t uuid; } __attribute__((packed, aligned(4))) result;
    if (getattrlist(path, &attrs, &result, sizeof(result), 0) < 0) return errno;
    uuid_unparse_lower(result.uuid, out);
    return 0;
}
*/
import "C"

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

func readDirectory(ctx context.Context, path string, visit func(dirItem) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	batch := directoryBufferPool.Get().(*[64 << 10]byte)
	defer directoryBufferPool.Put(batch)
	buf := batch[:]
	firstBatch := true
	var sizes C.int
	if ctx.Value(sizeScanKey{}) != nil {
		sizes = 1
	}
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		var errno C.int
		count := int(C.xf_directory_batch(C.int(f.Fd()), unsafe.Pointer(&buf[0]), C.size_t(len(buf)), sizes, &errno))
		if count < 0 {
			if firstBatch && (errno == C.ENOTSUP || errno == C.EINVAL) {
				return readDarwinFallback(ctx, path, visit)
			}
			return syscall.Errno(errno)
		}
		if count == 0 {
			return nil
		}
		firstBatch = false
		offset := 0
		for i := 0; i < count; i++ {
			if offset+48 > len(buf) {
				return errors.New("目录批量记录长度无效")
			}
			rec := buf[offset:]
			length := int(binary.LittleEndian.Uint32(rec))
			if length < 48 || length > len(rec) {
				return errors.New("目录批量记录被截断")
			}
			rec = rec[:length]
			attrs := binary.LittleEndian.Uint32(rec[4:])
			nameOffset := int(int32(binary.LittleEndian.Uint32(rec[24:]))) + 24
			nameLen := int(binary.LittleEndian.Uint32(rec[28:]))
			required := uint32(C.ATTR_CMN_NAME | C.ATTR_CMN_OBJTYPE | C.ATTR_CMN_FLAGS | C.ATTR_CMN_FILEID)
			if attrs&required != required || nameLen < 2 || nameOffset < 48 || nameOffset > length-nameLen || rec[nameOffset+nameLen-1] != 0 {
				return errors.New("目录批量名称偏移无效")
			}
			raw := rec[nameOffset : nameOffset+nameLen-1]
			if !utf8.Valid(raw) {
				return errors.New("目录名称不是有效 UTF-8")
			}
			item := dirItem{Name: string(raw)}
			typ := binary.LittleEndian.Uint32(rec[32:])
			// ATTR_CMN_MODTIME precedes flags and file ID in the packed record.
			pos := 36
			if sizes != 0 {
				if length < 64 || nameOffset < 64 {
					return errors.New("目录批量时间记录被截断")
				}
				if attrs&uint32(C.ATTR_CMN_MODTIME) != 0 {
					item.Modified = int64(binary.LittleEndian.Uint64(rec[36:]))*1000 + int64(binary.LittleEndian.Uint64(rec[44:]))/1e6
				}
				pos += 16
				if typ == 1 {
					item.Regular = true
					if binary.LittleEndian.Uint32(rec[16:])&uint32(C.ATTR_FILE_DATALENGTH) != 0 {
						if length < 72 || nameOffset < 72 {
							return errors.New("目录批量大小记录被截断")
						}
						item.Size = int64(binary.LittleEndian.Uint64(rec[64:]))
					} else {
						// A filesystem may support bulk enumeration but omit length.
						info, e := os.Lstat(filepath.Join(path, item.Name))
						if e != nil || !info.Mode().IsRegular() {
							return errors.New("文件大小无法读取")
						}
						item.Size = info.Size()
					}
				}
			}
			flags := binary.LittleEndian.Uint32(rec[pos:])
			item.Object = binary.LittleEndian.Uint64(rec[pos+4:])
			if typ == 2 {
				item.Flags |= flagDir
			}
			if typ == 5 {
				item.Flags |= flagLink
			}
			if flags&0x8000 != 0 {
				item.Flags |= flagHidden
			}
			if item.Name != "." && item.Name != ".." {
				if err = visit(item); err != nil {
					return err
				}
			}
			offset += length
		}
	}
}
func readDarwinFallback(ctx context.Context, path string, visit func(dirItem) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		items, err := f.Readdir(256)
		for _, i := range items {
			if e := ctx.Err(); e != nil {
				return e
			}
			n := dirItem{Name: i.Name(), Object: objectID(i), Size: i.Size(), Modified: i.ModTime().UnixMilli(), Regular: i.Mode().IsRegular()}
			if i.IsDir() {
				n.Flags |= flagDir
			}
			if i.Mode()&os.ModeSymlink != 0 {
				n.Flags |= flagLink
			}
			if st, ok := i.Sys().(*syscall.Stat_t); ok && st.Flags&0x8000 != 0 {
				n.Flags |= flagHidden
			}
			if e := visit(n); e != nil {
				return e
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
func volumeID(path string) (string, error) {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	var buf [37]C.char
	err := C.xf_volume_id(p, &buf[0])
	if err != 0 {
		return "", syscall.Errno(err)
	}
	id := C.GoString(&buf[0])
	if strings.Trim(id, "0-") == "" {
		var s syscall.Stat_t
		if e := syscall.Stat(path, &s); e != nil {
			return "", e
		}
		return fmt.Sprint(s.Dev), nil
	}
	return id, nil
}
func objectID(i os.FileInfo) uint64 {
	if s, ok := i.Sys().(*syscall.Stat_t); ok {
		return s.Ino
	}
	return 0
}
func networkPath(path string) bool {
	var s syscall.Statfs_t
	return syscall.Statfs(path, &s) == nil && s.Flags&0x1000 == 0
} // MNT_LOCAL
