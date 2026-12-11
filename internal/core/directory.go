package core

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type DirectoryEntry struct {
	Name      string `json:"name"`
	Relative  string `json:"relative"`
	Size      string `json:"size"`
	Type      string `json:"type"`
	Extension string `json:"extension"`
	Created   string `json:"created"`
	Modified  string `json:"modified"`
	Absolute  string `json:"absolute"`
	Parent    string `json:"parent"`
	Depth     int    `json:"depth"`
	Bytes     string `json:"bytes"`
}

type DirectoryExportOptions struct {
	Recursive bool     `json:"recursive"`
	Columns   []string `json:"columns"`
}

var directoryColumns = []struct{ id, label string }{
	{"name", "名称"}, {"relative", "相对路径"}, {"type", "类型"}, {"extension", "文件类型"}, {"size", "大小"}, {"created", "创建时间"}, {"modified", "修改时间"},
	{"absolute", "完整路径"}, {"parent", "父级路径"}, {"depth", "层级"}, {"bytes", "大小（字节）"},
}

// ColumnIDs validates selections and returns the fixed display/export order.
func (options DirectoryExportOptions) ColumnIDs() ([]string, error) {
	if options.Columns == nil {
		return []string{"name", "relative", "type", "extension", "size", "created", "modified"}, nil
	}
	if len(options.Columns) == 0 {
		return nil, fmt.Errorf("请至少选择一列")
	}
	wanted := map[string]bool{}
	for _, id := range options.Columns {
		if wanted[id] {
			return nil, fmt.Errorf("重复的导出列：%s", id)
		}
		wanted[id] = true
	}
	ids := []string{}
	for _, column := range directoryColumns {
		if wanted[column.id] {
			ids = append(ids, column.id)
			delete(wanted, column.id)
		}
	}
	if len(wanted) != 0 {
		return nil, fmt.Errorf("包含无效的导出列")
	}
	return ids, nil
}

func directoryOptions(options []DirectoryExportOptions) DirectoryExportOptions {
	if len(options) > 0 {
		return options[0]
	}
	// Existing core callers retain their original recursive, three-column export.
	return DirectoryExportOptions{Recursive: true, Columns: []string{"name", "relative", "size"}}
}

type DirectoryPreview struct {
	Text               string           `json:"text"`
	Entries            []DirectoryEntry `json:"entries"`
	SkippedDirectories []string         `json:"skippedDirectories"`
	Limited            bool             `json:"limited"`
}

const directoryExportLimit = 10000
const directoryExportLimitNotice = "（已达 10000 项上限，已停止扫描）"

type directoryExportNode struct {
	name     string
	relative string
	dir      bool
	mode     fs.FileMode
	bytes    int64
	complete bool
	children []*directoryExportNode
	path     string
	created  string
	modified string
	shallow  bool
}

// scanDirectoryExport opens directories lazily so the limit also stops filesystem work.
func scanDirectoryExport(ctx context.Context, path string, hidden, table bool, options ...DirectoryExportOptions) (*directoryExportNode, int, []string, error) {
	root, err := Canonical(path)
	if err != nil {
		return nil, 0, nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, 0, nil, err
	}
	if !info.IsDir() {
		return nil, 0, nil, fmt.Errorf("来源不是目录：%s", root)
	}
	tree, count, skipped, err := scanDirectoryExportTree(ctx, hidden, table, func(relative string) (fs.ReadDirFile, error) {
		path := filepath.Join(root, filepath.FromSlash(relative))
		if err := CheckParents(path); err != nil {
			return nil, err
		}
		return os.Open(path)
	}, options...)
	if tree != nil {
		tree.path = root
	}
	for i, relative := range skipped {
		skipped[i] = filepath.Join(root, filepath.FromSlash(relative))
	}
	return tree, count, skipped, err
}

func scanDirectoryExportTree(ctx context.Context, hidden, table bool, open func(string) (fs.ReadDirFile, error), options ...DirectoryExportOptions) (*directoryExportNode, int, []string, error) {
	recursive := directoryOptions(options).Recursive
	root := &directoryExportNode{relative: ".", dir: true}
	count := 0
	skipped := []string{}
	directoryError := func(dir *directoryExportNode, err error) error {
		if dir != root && os.IsPermission(err) {
			skipped = append(skipped, dir.relative)
			return nil
		}
		return err
	}
	var scan func(*directoryExportNode) error
	scan = func(dir *directoryExportNode) error {
		if err := CheckContext(ctx); err != nil {
			return err
		}
		file, err := open(dir.relative)
		if err != nil {
			return directoryError(dir, err)
		}
		defer file.Close()
		// Sort only the retained entries, never enumerate a whole large directory for sorting.
		defer func() {
			sort.Slice(dir.children, func(i, j int) bool { return dir.children[i].name < dir.children[j].name })
		}()
		complete := true
		for count < directoryExportLimit {
			if err := CheckContext(ctx); err != nil {
				return err
			}
			entries, err := file.ReadDir(1)
			if len(entries) == 0 {
				if err == io.EOF {
					dir.complete = complete
					return nil
				}
				if err != nil {
					return directoryError(dir, err)
				}
				continue
			}
			if err != nil && err != io.EOF {
				return directoryError(dir, err)
			}
			entry := entries[0]
			if !hidden && strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			if table && entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			relative := entry.Name()
			if dir.relative != "." {
				relative = dir.relative + "/" + relative
			}
			info, err := entry.Info()
			if err != nil {
				if entry.IsDir() && os.IsPermission(err) {
					dir.children = append(dir.children, &directoryExportNode{name: entry.Name(), relative: relative, dir: true, shallow: !recursive})
					skipped = append(skipped, relative)
					count++
					complete = false
					continue
				}
				return err
			}
			if table && !entry.IsDir() && !info.Mode().IsRegular() {
				continue
			}
			node := &directoryExportNode{name: entry.Name(), relative: relative, dir: entry.IsDir(), mode: info.Mode()}
			if table {
				node.created = directoryTime(directoryCreatedTime(info))
				node.modified = directoryTime(info.ModTime())
			}
			dir.children = append(dir.children, node)
			count++
			if node.dir {
				// The final directory itself is retained, but must never be opened at the limit.
				node.shallow = !recursive
				if recursive && count < directoryExportLimit {
					if err := scan(node); err != nil {
						return err
					}
				}
				complete = complete && node.complete
			} else if info.Mode().IsRegular() {
				node.bytes = info.Size()
			}
			dir.bytes += node.bytes
		}
		return nil
	}
	if err := scan(root); err != nil {
		return nil, 0, nil, err
	}
	sort.Strings(skipped)
	return root, count, skipped, nil
}

func PreviewDirectory(ctx context.Context, path string, hidden, table bool, options ...DirectoryExportOptions) (DirectoryPreview, error) {
	if table {
		if _, err := directoryOptions(options).ColumnIDs(); err != nil {
			return DirectoryPreview{}, err
		}
	}
	root, count, skipped, err := scanDirectoryExport(ctx, path, hidden, table, options...)
	if err != nil {
		return DirectoryPreview{}, err
	}
	preview := DirectoryPreview{SkippedDirectories: skipped, Limited: count == directoryExportLimit}
	if table {
		preview.Entries = directoryEntries(root)
	} else {
		preview.Text = directoryText(root, count)
	}
	return preview, nil
}

// DirectoryEntries lists at most 10000 directories and regular files without following links.
func DirectoryEntries(ctx context.Context, path string, hidden bool, options ...DirectoryExportOptions) ([]DirectoryEntry, error) {
	preview, err := PreviewDirectory(ctx, path, hidden, true, options...)
	if err != nil {
		return nil, err
	}
	return preview.Entries, nil
}

func directoryEntries(root *directoryExportNode) []DirectoryEntry {
	rows := []DirectoryEntry{}
	var appendRows func(*directoryExportNode)
	appendRows = func(dir *directoryExportNode) {
		for _, node := range dir.children {
			size := directorySizeText(node.bytes)
			bytes := strconv.FormatInt(node.bytes, 10)
			kind, extension := "文件", strings.ToLower(strings.TrimPrefix(filepath.Ext(node.name), "."))
			if strings.LastIndex(node.name, ".") <= 0 {
				extension = ""
			}
			if node.dir && !node.complete {
				size = "未完整统计"
				bytes = ""
			}
			if node.dir {
				kind, extension = "文件夹", ""
				if node.shallow {
					size = "未统计"
					bytes = ""
				}
			}
			parent := filepath.ToSlash(filepath.Dir(filepath.FromSlash(node.relative)))
			if parent == "." {
				parent = ""
			}
			rows = append(rows, DirectoryEntry{Name: node.name, Relative: node.relative, Size: size, Type: kind, Extension: extension,
				Created: node.created, Modified: node.modified, Absolute: filepath.Join(root.path, filepath.FromSlash(node.relative)), Parent: parent, Depth: strings.Count(node.relative, "/") + 1, Bytes: bytes})
			appendRows(node)
		}
	}
	appendRows(root)
	return rows
}

func directoryTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Local().Format("2006-01-02 15:04:05")
}

func (entry DirectoryEntry) column(id string) string {
	switch id {
	case "name":
		return entry.Name
	case "relative":
		return entry.Relative
	case "size":
		return entry.Size
	case "type":
		return entry.Type
	case "extension":
		return entry.Extension
	case "created":
		return entry.Created
	case "modified":
		return entry.Modified
	case "absolute":
		return entry.Absolute
	case "parent":
		return entry.Parent
	case "depth":
		return strconv.Itoa(entry.Depth)
	case "bytes":
		return entry.Bytes
	}
	return ""
}

func directorySizeText(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	value := float64(bytes)
	units := []string{"KB", "MB", "GB", "TB"}
	for index, unit := range units {
		value /= 1024
		if value < 1024 || index == len(units)-1 {
			if value < 10 {
				return fmt.Sprintf("%.1f %s", math.Round(value*10)/10, unit)
			}
			return fmt.Sprintf("%.0f %s", math.Round(value), unit)
		}
	}
	return ""
}

func WriteDirectoryCSV(ctx context.Context, source, destination string, hidden bool, options ...DirectoryExportOptions) error {
	ids, err := directoryOptions(options).ColumnIDs()
	if err != nil {
		return err
	}
	rows, err := DirectoryEntries(ctx, source, hidden, options...)
	if err != nil {
		return err
	}
	var out strings.Builder
	out.WriteString("\ufeff")
	writer := csv.NewWriter(&out)
	header := []string{}
	for _, column := range directoryColumns {
		for _, id := range ids {
			if column.id == id {
				header = append(header, column.label)
			}
		}
	}
	if err := writer.Write(header); err != nil {
		return err
	}
	for _, row := range rows {
		if err := CheckContext(ctx); err != nil {
			return err
		}
		values := make([]string, len(ids))
		for i, id := range ids {
			values[i] = row.column(id)
		}
		if err := writer.Write(values); err != nil {
			return err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return err
	}
	return writeDirectoryExport(ctx, destination, out.String())
}

type DirectoryCount struct {
	Folders int   `json:"folders"`
	Files   int   `json:"files"`
	Bytes   int64 `json:"bytes"`
}

// DirectoryText lists at most 10000 names without following directory or file symlinks.
func DirectoryText(ctx context.Context, path string, hidden bool, options ...DirectoryExportOptions) (string, error) {
	preview, err := PreviewDirectory(ctx, path, hidden, false, options...)
	return preview.Text, err
}

func directoryText(root *directoryExportNode, count int) string {
	nested := false
	for _, entry := range root.children {
		if entry.dir {
			nested = true
			break
		}
	}
	var out strings.Builder
	if nested {
		out.WriteString(".\n")
	}
	escape := strings.NewReplacer("\\", "\\\\", "\r", "\\r", "\n", "\\n", "\t", "\\t")
	var write func(*directoryExportNode, string, bool)
	write = func(dir *directoryExportNode, prefix string, tree bool) {
		for index, entry := range dir.children {
			last := index == len(dir.children)-1
			if tree {
				out.WriteString(prefix)
				if last {
					out.WriteString("└── ")
				} else {
					out.WriteString("├── ")
				}
			}
			out.WriteString(escape.Replace(entry.name))
			if entry.mode&os.ModeSymlink != 0 {
				out.WriteString(" [链接]")
			} else if !entry.dir && !entry.mode.IsRegular() {
				out.WriteString(" [特殊文件]")
			}
			out.WriteByte('\n')
			if entry.dir {
				indent := "│   "
				if last {
					indent = "    "
				}
				write(entry, prefix+indent, true)
			}
		}
	}
	write(root, "", nested)
	if count == directoryExportLimit {
		out.WriteString("\n" + directoryExportLimitNotice + "\n")
	}
	return out.String()
}

// WriteDirectoryText never replaces an existing file, including a symlink.
func WriteDirectoryText(ctx context.Context, source, destination string, hidden bool, options ...DirectoryExportOptions) error {
	text, err := DirectoryText(ctx, source, hidden, options...)
	if err != nil {
		return err
	}
	return writeDirectoryExport(ctx, destination, text)
}

func writeDirectoryExport(ctx context.Context, destination, text string) error {
	if err := CheckContext(ctx); err != nil {
		return err
	}
	parent, err := Canonical(filepath.Dir(destination))
	if err != nil {
		return err
	}
	destination = filepath.Join(parent, filepath.Base(destination))
	if err = CheckParents(destination); err != nil {
		return err
	}
	file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		file.Close()
		if !complete {
			os.Remove(destination)
		}
	}()
	if _, err = io.WriteString(file, text); err != nil {
		return err
	}
	if err = CheckContext(ctx); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	complete = true
	return nil
}
