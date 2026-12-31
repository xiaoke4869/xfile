package search

import (
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"unicode/utf16"
)

type usnRecord struct {
	Object, Parent, USN uint64
	Reason, Attributes  uint32
	Name                string
}
type journalInfo struct{ ID, First, Next, Lowest uint64 }

func validMetadataRequest(request []byte) bool {
	if len(request) != 24 || request[0] < 1 || request[0] > 3 {
		return false
	}
	for _, b := range request[1:8] {
		if b != 0 {
			return false
		}
	}
	a, b := binary.LittleEndian.Uint64(request[8:]), binary.LittleEndian.Uint64(request[16:])
	switch request[0] {
	case 1:
		return a == 0 && b == 0
	case 2:
		return b == 0
	case 3:
		return a <= math.MaxInt64 && b != 0
	}
	return false
}

func metadataResponseSize(header []byte) (uint32, uint32, error) {
	if len(header) != 8 {
		return 0, 0, errors.New("索引响应头被截断")
	}
	status, n := binary.LittleEndian.Uint32(header), binary.LittleEndian.Uint32(header[4:])
	if n > 1<<20 || status != 0 && n != 0 {
		return 0, 0, errors.New("索引辅助进程响应越界")
	}
	return status, n, nil
}

func (j journalInfo) valid(id, cursor uint64) bool {
	return j.ID == id && cursor >= j.First && cursor >= j.Lowest && cursor <= j.Next
}

func decodeWindowsName(b []byte) (string, error) {
	if len(b)%2 != 0 || len(b) > 65534 {
		return "", errors.New("Windows 文件名长度无效")
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	for i := 0; i < len(u); i++ {
		if u[i] >= 0xD800 && u[i] <= 0xDBFF {
			if i+1 == len(u) || u[i+1] < 0xDC00 || u[i+1] > 0xDFFF {
				return "", errors.New("Windows 文件名含有无法无损显示的 UTF-16")
			}
			i++
		} else if u[i] >= 0xDC00 && u[i] <= 0xDFFF {
			return "", errors.New("Windows 文件名含有无法无损显示的 UTF-16")
		}
	}
	s := string(utf16.Decode(u))
	if strings.ContainsAny(s, "\x00/\\") {
		return "", errors.New("Windows 文件名含非法分隔符")
	}
	return s, nil
}

func decodeWindowsZName(units []uint16) (string, error) {
	b := make([]byte, 0, len(units)*2)
	for _, u := range units {
		if u == 0 {
			return decodeWindowsName(b)
		}
		b = append(b, byte(u), byte(u>>8))
	}
	return "", errors.New("Windows 文件名缺少结束标记")
}
func parseUSN(data []byte, visit func(usnRecord) error) error {
	for len(data) > 0 {
		if len(data) < 60 {
			return errors.New("USN 记录被截断")
		}
		length := int(binary.LittleEndian.Uint32(data))
		version := binary.LittleEndian.Uint16(data[4:])
		if length < 60 || length > len(data) || length%8 != 0 {
			return errors.New("USN 记录长度无效")
		}
		if version != 2 {
			return errors.New("当前 NTFS 索引仅支持 USN v2 记录，将使用目录扫描")
		}
		rec := data[:length]
		nameLen := int(binary.LittleEndian.Uint16(rec[56:]))
		offset := int(binary.LittleEndian.Uint16(rec[58:]))
		if nameLen == 0 || offset < 60 || offset > length-nameLen {
			return errors.New("USN 名称偏移无效")
		}
		name, err := decodeWindowsName(rec[offset : offset+nameLen])
		if err != nil {
			return err
		}
		r := usnRecord{Object: binary.LittleEndian.Uint64(rec[8:]), Parent: binary.LittleEndian.Uint64(rec[16:]), USN: binary.LittleEndian.Uint64(rec[24:]), Reason: binary.LittleEndian.Uint32(rec[40:]), Attributes: binary.LittleEndian.Uint32(rec[52:]), Name: name}
		if err = visit(r); err != nil {
			return err
		}
		data = data[length:]
	}
	return nil
}
func parseWindowsDirectory(data []byte, visit func(dirItem) error) error {
	for {
		if len(data) < 104 {
			return errors.New("Windows 目录记录被截断")
		}
		next := int(binary.LittleEndian.Uint32(data))
		length := int(binary.LittleEndian.Uint32(data[60:]))
		end := len(data)
		if next != 0 {
			if next < 104 || next%8 != 0 || next > len(data) {
				return errors.New("Windows 目录记录偏移无效")
			}
			end = next
		}
		if length == 0 || length > end-104 {
			return errors.New("Windows 目录名称越界")
		}
		name, err := decodeWindowsName(data[104 : 104+length])
		if err != nil {
			return err
		}
		attrs := binary.LittleEndian.Uint32(data[56:])
		item := dirItem{Name: name, Object: binary.LittleEndian.Uint64(data[96:])}
		item.Size = int64(binary.LittleEndian.Uint64(data[40:]))
		item.Modified = int64(binary.LittleEndian.Uint64(data[24:]))/10000 - 11644473600000
		item.Regular = attrs&(0x10|0x400|0x40) == 0
		if attrs&0x10 != 0 {
			item.Flags |= flagDir
		}
		if attrs&0x400 != 0 {
			item.Flags |= flagLink
		}
		if attrs&2 != 0 {
			item.Flags |= flagHidden
		}
		if name != "." && name != ".." {
			if err = visit(item); err != nil {
				return err
			}
		}
		if next == 0 {
			return nil
		}
		data = data[next:]
	}
}
