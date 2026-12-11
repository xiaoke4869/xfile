package search

import (
	"encoding/binary"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"unicode/utf16"
)

func utf16Bytes(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[2*i:], c)
	}
	return b
}
func usnBytes(name string) []byte {
	b := utf16Bytes(name)
	record := make([]byte, (60+len(b)+7)&^7)
	binary.LittleEndian.PutUint32(record, uint32(len(record)))
	binary.LittleEndian.PutUint16(record[4:], 2)
	binary.LittleEndian.PutUint64(record[8:], 77)
	binary.LittleEndian.PutUint64(record[16:], 5)
	binary.LittleEndian.PutUint64(record[24:], 100)
	binary.LittleEndian.PutUint32(record[40:], 0x100)
	binary.LittleEndian.PutUint32(record[52:], 0x10)
	binary.LittleEndian.PutUint16(record[56:], uint16(len(b)))
	binary.LittleEndian.PutUint16(record[58:], 60)
	copy(record[60:], b)
	return record
}

func TestWindowsMetadataCodecs(t *testing.T) {
	data := usnBytes("中文 😀.txt")
	var got []usnRecord
	if err := parseUSN(data, func(r usnRecord) error { got = append(got, r); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "中文 😀.txt" || got[0].Object != 77 || got[0].Parent != 5 || got[0].USN != 100 || got[0].Reason != 0x100 {
		t.Fatalf("wrong USN: %+v", got)
	}
	for _, mutate := range []func([]byte) []byte{
		func(b []byte) []byte { return b[:59] }, func(b []byte) []byte { binary.LittleEndian.PutUint32(b, 59); return b }, func(b []byte) []byte { b[4] = 3; return b }, func(b []byte) []byte { binary.LittleEndian.PutUint16(b[58:], 65534); return b }, func(b []byte) []byte { b[56] = 1; return b },
	} {
		if err := parseUSN(mutate(append([]byte{}, data...)), func(usnRecord) error { return nil }); err == nil {
			t.Fatal("invalid USN accepted")
		}
	}
	for _, b := range [][]byte{{0, 0xd8}, {0, 0xdc}, {0, 0xd8, 65, 0}, {0}, {0, 0}, {'/', 0}, {'\\', 0}} {
		if _, err := decodeWindowsName(b); err == nil {
			t.Fatalf("invalid UTF16 accepted %v", b)
		}
	}
	name := utf16Bytes("硬链接.txt")
	record := make([]byte, 104+len(name))
	binary.LittleEndian.PutUint32(record[56:], 0x10|0x400|2)
	binary.LittleEndian.PutUint32(record[60:], uint32(len(name)))
	binary.LittleEndian.PutUint64(record[96:], 900)
	copy(record[104:], name)
	var item dirItem
	if err := parseWindowsDirectory(record, func(i dirItem) error { item = i; return nil }); err != nil {
		t.Fatal(err)
	}
	if item.Object != 900 || item.Flags != flagDir|flagLink|flagHidden || item.Name != "硬链接.txt" {
		t.Fatalf("wrong directory record %+v", item)
	}
	for _, size := range []uint32{1, 103, 108, 0xffffffff} {
		broken := append([]byte{}, record...)
		binary.LittleEndian.PutUint32(broken, size)
		if err := parseWindowsDirectory(broken, func(dirItem) error { return nil }); err == nil {
			t.Fatal("invalid next offset accepted")
		}
	}
	j := journalInfo{ID: 1, First: 20, Lowest: 30, Next: 100}
	for _, c := range []uint64{30, 90, 100} {
		if !j.valid(1, c) {
			t.Fatal("valid journal rejected")
		}
	}
	if j.valid(2, 80) || j.valid(1, 29) || j.valid(1, 101) {
		t.Fatal("journal gap accepted")
	}
}

func TestWindowsNotificationsBoundaries(t *testing.T) {
	name := utf16Bytes(`子目录\文件.txt`)
	b := make([]byte, 12+len(name))
	binary.LittleEndian.PutUint32(b[8:], uint32(len(name)))
	copy(b[12:], name)
	root := t.TempDir()
	paths, err := decodeDirectoryNotifications(root, b, filepath.Join, filepath.Dir)
	if err != nil || !reflect.DeepEqual(paths, []string{filepath.Join(root, "子目录")}) {
		t.Fatalf("notification: %v %v", paths, err)
	}
	for _, s := range []string{`..\outside`, `\absolute`, `a\\b`, "a\x00b"} {
		if _, err := decodeWindowsRelativeName(utf16Bytes(s)); err == nil {
			t.Fatalf("invalid relative name %q", s)
		}
	}
	for _, data := range [][]byte{{}, {0}, {0, 0xd8}, {'a', 0, '/'}} {
		if _, err := decodeWindowsRelativeName(data); err == nil {
			t.Fatal("malformed relative UTF16 accepted")
		}
	}
}

func FuzzMetadataBounds(f *testing.F) {
	f.Add(usnBytes("test.txt"))
	f.Add([]byte{1, 2, 3})
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 1<<20 {
			return
		}
		_ = parseUSN(b, func(usnRecord) error { return nil })
		_ = parseWindowsDirectory(b, func(dirItem) error { return nil })
		_, _ = decodeWindowsRelativeName(b)
	})
}

func TestRestrictedMetadataProtocol(t *testing.T) {
	for _, op := range []byte{1, 2, 3} {
		request := make([]byte, 24)
		request[0] = op
		if op == 3 {
			binary.LittleEndian.PutUint64(request[16:], 55)
		}
		if !validMetadataRequest(request) {
			t.Fatal("valid metadata request rejected")
		}
	}
	for _, op := range []byte{0, 4, 255} {
		request := make([]byte, 24)
		request[0] = op
		if validMetadataRequest(request) {
			t.Fatal("unsupported command accepted")
		}
	}
	for _, request := range [][]byte{{1}, make([]byte, 25), append([]byte{1, 1}, make([]byte, 22)...)} {
		if validMetadataRequest(request) {
			t.Fatal("invalid request shape accepted")
		}
	}
	request := make([]byte, 24)
	request[0] = 1
	request[8] = 1
	if validMetadataRequest(request) {
		t.Fatal("query accepted arbitrary payload")
	}
	request[0] = 3
	binary.LittleEndian.PutUint64(request[8:], 1<<63)
	request[16] = 1
	if validMetadataRequest(request) {
		t.Fatal("negative USN accepted")
	}
	header := make([]byte, 8)
	binary.LittleEndian.PutUint32(header[4:], 1<<20)
	if _, n, err := metadataResponseSize(header); err != nil || n != 1<<20 {
		t.Fatal("valid frame rejected")
	}
	binary.LittleEndian.PutUint32(header[4:], 1<<20+1)
	if _, _, err := metadataResponseSize(header); err == nil {
		t.Fatal("oversized frame accepted")
	}
	binary.LittleEndian.PutUint32(header, 5)
	binary.LittleEndian.PutUint32(header[4:], 1)
	if _, _, err := metadataResponseSize(header); err == nil {
		t.Fatal("error frame with body accepted")
	}
}

func TestWindowsNotificationBurstPreservesDirectoryScopes(t *testing.T) {
	root := t.TempDir()
	var data []byte
	for i := 0; i < 600; i++ {
		name := utf16Bytes(fmt.Sprintf("dir-%03d/file.txt", i))
		size := (12 + len(name) + 3) &^ 3
		record := make([]byte, size)
		if i < 599 {
			binary.LittleEndian.PutUint32(record, uint32(size))
		}
		binary.LittleEndian.PutUint32(record[4:], 1)
		binary.LittleEndian.PutUint32(record[8:], uint32(len(name)))
		copy(record[12:], name)
		data = append(data, record...)
	}
	n, err := directoryNotice(root, data, filepath.Join, filepath.Dir)
	if err != nil || n.Full || len(n.Paths) > 0 || len(n.Direct) != 600 || len(n.Files) != 0 {
		t.Fatalf("burst broadened: %d %+v %v", len(n.Direct), n, err)
	}
	// Modified can mean a directory ACL change, so retain recursive validation
	// of that exact entry while its parent listing remains a direct update.
	name := utf16Bytes("folder")
	data = make([]byte, 12+len(name))
	copy(data[12:], name)
	binary.LittleEndian.PutUint32(data[4:], 3)
	binary.LittleEndian.PutUint32(data[8:], uint32(len(name)))
	n, err = directoryNotice(root, data, filepath.Join, filepath.Dir)
	if err != nil || len(n.Paths) != 1 || n.Paths[0] != filepath.Join(root, "folder") || len(n.Direct) != 1 || n.Direct[0] != root || len(n.Files) != 1 || n.Files[0] != filepath.Join(root, "folder") {
		t.Fatalf("security scope lost: %+v %v", n, err)
	}
}
