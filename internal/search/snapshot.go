package search

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const snapshotVersion = "XFNAMES\x02"
const maxSnapshotBytes = 2 << 30

func rootID(path string) string { h := sha256.Sum256([]byte(path)); return hex.EncodeToString(h[:12]) }

// Immutable trees can be streamed without holding the engine's lock or duplicating
// every name. The checkpoint and all records are in the same checksummed file.
func saveSnapshot(ctx context.Context, path string, t *tree) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".search-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	defer f.Close()
	if err = f.Chmod(0600); err != nil {
		return err
	}
	b := bufio.NewWriterSize(f, 128<<10)
	h := crc32.NewIEEE()
	w := io.MultiWriter(b, h)
	write := func(v any) error { return binary.Write(w, binary.LittleEndian, v) }
	str := func(s string) error {
		if len(s) > 1<<20 {
			return errors.New("索引字段过长")
		}
		if e := write(uint32(len(s))); e != nil {
			return e
		}
		_, e := io.WriteString(w, s)
		return e
	}
	if _, err = io.WriteString(w, snapshotVersion); err != nil {
		return err
	}
	if err = str(t.Volume); err != nil {
		return err
	}
	for _, v := range []uint64{t.Journal, t.Checkpoint, uint64(len(t.Nodes))} {
		if err = write(v); err != nil {
			return err
		}
	}
	for i, n := range t.Nodes {
		if err = cancelled(ctx, i); err != nil {
			return err
		}
		if err = write(n.Parent); err != nil {
			return err
		}
		if err = write(n.Object); err != nil {
			return err
		}
		if err = write(n.Flags); err != nil {
			return err
		}
		if err = str(n.Name); err != nil {
			return err
		}
	}
	if err = binary.Write(b, binary.LittleEndian, h.Sum32()); err != nil {
		return err
	}
	if err = b.Flush(); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = replaceSnapshot(tmp, path); err != nil {
		return err
	}
	if dir, e := os.Open(filepath.Dir(path)); e == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func loadSnapshot(ctx context.Context, path, volume string) (*tree, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if stat.Size() < 40 || stat.Size() > maxSnapshotBytes {
		return nil, errors.New("索引缓存长度无效")
	}
	h := crc32.NewIEEE()
	limited := &io.LimitedReader{R: f, N: stat.Size() - 4}
	r := bufio.NewReaderSize(io.TeeReader(limited, h), 128<<10)
	read := func(v any) error { return binary.Read(r, binary.LittleEndian, v) }
	str := func() (string, error) {
		var n uint32
		if e := read(&n); e != nil {
			return "", e
		}
		if n > 1<<20 {
			return "", errors.New("索引字段长度无效")
		}
		b := make([]byte, int(n))
		_, e := io.ReadFull(r, b)
		if e == nil && !utf8.Valid(b) {
			return "", errors.New("索引名称编码无效")
		}
		return string(b), e
	}
	magic := make([]byte, len(snapshotVersion))
	if _, err = io.ReadFull(r, magic); err != nil || string(magic) != snapshotVersion {
		return nil, errors.New("索引缓存格式已变更")
	}
	t := &tree{}
	if t.Volume, err = str(); err != nil {
		return nil, err
	}
	if t.Volume != volume {
		return nil, errors.New("磁盘身份已变化，重新建立索引")
	}
	var count uint64
	for _, v := range []*uint64{&t.Journal, &t.Checkpoint, &count} {
		if err = read(v); err != nil {
			return nil, err
		}
	}
	if count == 0 || count > maxNodes || count > uint64(stat.Size()/17) {
		return nil, errors.New("索引记录数无效")
	}
	t.Nodes = make([]node, 0, int(count))
	for i := uint64(0); i < count; i++ {
		if err = cancelled(ctx, int(i)); err != nil {
			return nil, err
		}
		var n node
		if err = read(&n.Parent); err != nil {
			return nil, err
		}
		if err = read(&n.Object); err != nil {
			return nil, err
		}
		if err = read(&n.Flags); err != nil {
			return nil, err
		}
		if n.Name, err = str(); err != nil {
			return nil, err
		}
		if (i == 0 && n.Parent != 0) || (i > 0 && uint64(n.Parent) >= i) || n.Flags&^(flagDir|flagLink|flagHidden|flagBlocked) != 0 {
			return nil, errors.New("索引父目录或标记无效")
		}
		if i > 0 && (n.Name == "" || n.Name == "." || n.Name == ".." || strings.ContainsRune(n.Name, '\x00') || filepath.Base(n.Name) != n.Name) {
			return nil, errors.New("索引名称无效")
		}
		if i > 0 && t.Nodes[n.Parent].Flags&flagDir == 0 {
			return nil, errors.New("索引父项不是目录")
		}
		n.Fold = folded(n.Name)
		t.Nodes = append(t.Nodes, n)
	}
	if _, err = r.ReadByte(); err != io.EOF {
		return nil, errors.New("索引缓存包含多余数据")
	}
	var expected uint32
	if err = binary.Read(f, binary.LittleEndian, &expected); err != nil {
		return nil, err
	}
	if h.Sum32() != expected {
		return nil, fmt.Errorf("索引缓存校验失败")
	}
	if err = sortTree(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}
