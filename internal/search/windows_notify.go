package search

import (
	"encoding/binary"
	"errors"
	"strings"
)

func decodeDirectoryNotifications(root string, data []byte, join func(...string) string, dir func(string) string) ([]string, error) {
	paths := []string{}
	seen := map[string]bool{}
	for {
		if len(data) < 12 {
			return nil, errors.New("目录通知被截断")
		}
		next := int(binary.LittleEndian.Uint32(data))
		n := int(binary.LittleEndian.Uint32(data[8:]))
		end := len(data)
		if next != 0 {
			if next < 12 || next > len(data) || next%4 != 0 {
				return nil, errors.New("目录通知偏移无效")
			}
			end = next
		}
		if n == 0 || n > end-12 || n%2 != 0 {
			return nil, errors.New("目录通知名称无效")
		}
		// Notifications contain relative paths, unlike a single directory name.
		name, err := decodeWindowsRelativeName(data[12 : 12+n])
		if err != nil {
			return nil, err
		}
		path := join(root, name)
		if !within(root, path) {
			return nil, errors.New("目录通知超出索引范围")
		}
		parent := dir(path)
		if !seen[parent] {
			seen[parent] = true
			paths = append(paths, parent)
		}
		if next == 0 {
			return paths, nil
		}
		data = data[next:]
	}
}
func decodeWindowsRelativeName(data []byte) (string, error) {
	if len(data) == 0 || len(data)%2 != 0 {
		return "", errors.New("目录通知路径无效")
	}
	// Reuse strict surrogate validation while allowing the documented separator.
	b := append([]byte{}, data...)
	for i := 0; i+1 < len(b); i += 2 {
		if b[i] == '\\' && b[i+1] == 0 {
			b[i] = '/'
		}
	}
	// Split before validating components so embedded NUL and unpaired UTF-16 fail.
	parts := []string{}
	start := 0
	for i := 0; i <= len(b); i += 2 {
		if i == len(b) || (b[i] == '/' && b[i+1] == 0) {
			s, err := decodeWindowsName(b[start:i])
			if err != nil || s == "" || s == "." || s == ".." {
				return "", errors.New("目录通知路径无效")
			}
			parts = append(parts, s)
			start = i + 2
		}
	}
	return strings.Join(parts, "/"), nil
}

func directoryNotice(root string, data []byte, join func(...string) string, dir func(string) string) (watchNotice, error) {
	parents, err := decodeDirectoryNotifications(root, data, join, dir)
	if err != nil {
		return watchNotice{}, err
	}
	n := watchNotice{Direct: parents}
	// Modified notifications do not distinguish attribute from security changes.
	// Revalidate the affected entry's descendants when it is a directory.
	for len(data) >= 12 {
		size := int(binary.LittleEndian.Uint32(data[8:]))
		name, e := decodeWindowsRelativeName(data[12 : 12+size])
		if e != nil {
			return watchNotice{}, e
		}
		if binary.LittleEndian.Uint32(data[4:]) == 3 {
			n.Files = append(n.Files, join(root, name))
			n.Paths = append(n.Paths, join(root, name))
		}
		next := int(binary.LittleEndian.Uint32(data))
		if next == 0 {
			break
		}
		data = data[next:]
	}
	return n, nil
}
