package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type DirectoryCreationItem struct {
	Path     string `json:"path"`
	Relative string `json:"relative"`
	Line     int    `json:"line"`
	Depth    int    `json:"depth"`
	Existing bool   `json:"existing"`
	Error    string `json:"error"`
}

type DirectoryCreationPlan struct {
	ID        string                  `json:"id"`
	Directory string                  `json:"directory"`
	Items     []DirectoryCreationItem `json:"items"`
	Issues    []string                `json:"issues"`
	Create    int                     `json:"create"`
	Existing  int                     `json:"existing"`
}

// PlanTextDirectories is read-only; every line denotes directories, including names with dots.
func PlanTextDirectories(directory, text, format string) (DirectoryCreationPlan, error) {
	p := DirectoryCreationPlan{Items: []DirectoryCreationItem{}, Issues: []string{}}
	if len(text) > 1024*1024 {
		return p, errors.New("文本不能超过 1 MiB")
	}
	if format != "paths" && format != "tabs" {
		return p, errors.New("请选择路径列表或 Tab 缩进格式")
	}
	abs, err := filepath.Abs(directory)
	if err != nil || strings.TrimSpace(directory) == "" {
		return p, errors.New("请选择创建位置")
	}
	if err = CheckParents(abs); err != nil {
		return p, err
	}
	p.Directory, err = Canonical(abs)
	if err != nil {
		return p, err
	}
	info, err := os.Stat(p.Directory)
	if err != nil {
		return p, err
	}
	if !info.IsDir() {
		return p, errors.New("创建位置不是目录")
	}
	// Cache siblings per parent to use the actual spelling of existing names.
	names := map[string]map[string]string{}
	keys := map[string]func(string) string{}
	seen := map[string]int{}
	stack := []string{}
	for line, raw := range strings.Split(strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		var parts []string
		if format == "paths" {
			parts = strings.Split(raw, "/")
		} else {
			depth := len(raw) - len(strings.TrimLeft(raw, "\t"))
			name := raw[depth:]
			if strings.HasPrefix(name, " ") || depth > len(stack) {
				p.Issues = append(p.Issues, fmt.Sprintf("第 %d 行：请使用 Tab 缩进，且不能跨越层级", line+1))
				stack = nil
				continue
			}
			parts = append(append([]string{}, stack[:depth]...), name)
			stack = append([]string{}, parts...)
		}
		if len(parts) > 32 {
			p.Issues = append(p.Issues, fmt.Sprintf("第 %d 行：目录层级不能超过 32 层", line+1))
			continue
		}
		valid := true
		for _, part := range parts {
			if err = ValidName(part); err != nil {
				p.Issues = append(p.Issues, fmt.Sprintf("第 %d 行：%s", line+1, err))
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		parent := p.Directory
		parentIssue := ""
		for depth, part := range parts {
			key := keys[parent]
			if key == nil {
				key = ProbeNameKey(parent)
				keys[parent] = key
				names[parent] = map[string]string{}
				if parentIssue == "" {
					entries, readErr := os.ReadDir(parent)
					if readErr != nil && !os.IsNotExist(readErr) {
						parentIssue = "无法读取父目录，请检查访问权限"
					}
					for _, entry := range entries {
						k := key(entry.Name())
						if previous, ok := names[parent][k]; ok && previous != entry.Name() {
							parentIssue = "父目录包含大小写或 Unicode 等价的重名项目，请先调整"
						}
						names[parent][k] = entry.Name()
					}
				}
			}
			nameKey := key(part)
			if actual, ok := names[parent][nameKey]; ok {
				part = actual
			} else {
				names[parent][nameKey] = part
			}
			target := filepath.Join(parent, part)
			if index, ok := seen[target]; ok {
				parent, parentIssue = target, p.Items[index].Error
				continue
			}
			item := DirectoryCreationItem{Path: target, Line: line + 1, Depth: depth, Error: parentIssue}
			rel, _ := filepath.Rel(p.Directory, target)
			item.Relative = filepath.ToSlash(rel)
			if item.Error == "" {
				entry, statErr := os.Lstat(target)
				switch {
				case statErr == nil && entry.IsDir():
					item.Existing = true
				case statErr == nil:
					item.Error = "同名项目不是普通目录（文件、链接或特殊项目），请修改名称"
				case !os.IsNotExist(statErr):
					item.Error = "无法检查目录，请检查访问权限"
				}
			}
			if item.Error != "" {
				p.Issues = append(p.Issues, fmt.Sprintf("第 %d 行：%s：%s", line+1, item.Relative, item.Error))
			} else if item.Existing {
				p.Existing++
			} else {
				p.Create++
			}
			seen[target] = len(p.Items)
			p.Items = append(p.Items, item)
			if len(p.Items) > 5000 {
				return p, errors.New("展开后的目录不能超过 5,000 个")
			}
			parent, parentIssue = target, item.Error
		}
	}
	if len(p.Items) == 0 && len(p.Issues) == 0 {
		p.Issues = append(p.Issues, "请输入目录文本")
	}
	// Group descendants with their parent even when input paths are interleaved.
	children := map[string][]DirectoryCreationItem{}
	for _, item := range p.Items {
		parent := filepath.Dir(item.Path)
		children[parent] = append(children[parent], item)
	}
	p.Items = []DirectoryCreationItem{}
	var appendChildren func(string)
	appendChildren = func(parent string) {
		for _, item := range children[parent] {
			p.Items = append(p.Items, item)
			appendChildren(item.Path)
		}
	}
	appendChildren(p.Directory)
	data, _ := json.Marshal(p)
	sum := sha256.Sum256(data)
	p.ID = hex.EncodeToString(sum[:])
	return p, nil
}

// CreatePlannedDirectories never creates an unplanned parent or replaces an entry.
func CreatePlannedDirectories(p DirectoryCreationPlan) OperationResult {
	result := OperationResult{Items: []OperationItem{}}
	failed := map[string]bool{}
	for _, entry := range p.Items {
		if entry.Existing {
			continue
		}
		item := OperationItem{Source: p.Directory, Target: entry.Path}
		if failed[filepath.Dir(entry.Path)] {
			item.Error = "父目录创建失败，已跳过"
		} else if err := CheckParents(entry.Path); err != nil {
			item.Error = err.Error()
		} else if err = os.Mkdir(entry.Path, 0755); err != nil {
			item.Error = err.Error()
		}
		failed[entry.Path] = item.Error != ""
		result.Items = append(result.Items, item)
	}
	return result
}
