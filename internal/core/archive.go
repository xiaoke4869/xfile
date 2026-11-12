package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ArchiveConfig struct {
	Source          string            `json:"source"`
	Target          string            `json:"target"`
	Recursive       bool              `json:"recursive"`
	Hidden          bool              `json:"hidden"`
	Primary         string            `json:"primary"`
	Secondary       string            `json:"secondary"`
	DateGranularity string            `json:"dateGranularity"`
	Duplicate       string            `json:"duplicate"`
	TypeRules       *ArchiveTypeRules `json:"typeRules,omitempty"`
}

type ArchivePlan struct {
	ID       string        `json:"id"`
	Config   ArchiveConfig `json:"config"`
	Files    []File        `json:"files"`
	Existing []Entry       `json:"existing"`
	Excluded []string      `json:"excluded"`
	Issues   []string      `json:"issues"`
	Bytes    int64         `json:"bytes"`
	Renamed  int           `json:"renamed"`
}

func archiveGroup(f File, dimension, granularity string, rules ...ArchiveTypeRules) string {
	switch dimension {
	case "type":
		var mapping ArchiveTypeRules
		if len(rules) > 0 {
			mapping = rules[0]
		} else {
			mapping = DefaultArchiveTypeRules()
		}
		ext := strings.ToLower(filepath.Ext(filepath.Base(f.Source)))
		if ext == "" || ext == strings.ToLower(filepath.Base(f.Source)) {
			return mapping.NoExtension
		}
		for _, category := range mapping.Categories {
			if strings.Contains(" "+category.Extensions+" ", " "+ext+" ") {
				return category.Name
			}
		}
		return mapping.Other
	case "date":
		layout := "2006-01"
		if granularity == "year" {
			layout = "2006"
		}
		return time.Unix(0, f.Modified).In(time.Local).Format(layout)
	case "size":
		switch {
		case f.Size < 1<<20:
			return "小于1MiB"
		case f.Size < 10<<20:
			return "1MiB至10MiB"
		case f.Size < 100<<20:
			return "10MiB至100MiB"
		case f.Size < 1<<30:
			return "100MiB至1GiB"
		default:
			return "至少1GiB"
		}
	}
	return ""
}

// BuildArchivePlan is read-only; all final names are reserved before execution.
func BuildArchivePlan(ctx context.Context, c ArchiveConfig) (p ArchivePlan, err error) {
	ctx, cancel := context.WithTimeout(ctx, ArchiveScanTimeout)
	defer cancel()
	defer func() {
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			p = ArchivePlan{}
			if errors.Is(err, context.DeadlineExceeded) {
				err = fmt.Errorf("归档扫描超过 30 秒，请选择更小的目录或关闭递归：%w", err)
			}
		}
	}()
	p = ArchivePlan{Config: c, Files: []File{}, Existing: []Entry{}, Excluded: []string{}, Issues: []string{}}
	if err = CheckContext(ctx); err != nil {
		return p, err
	}
	dimension := func(s string) bool { return s == "type" || s == "date" || s == "size" }
	if !dimension(c.Primary) || c.Secondary != "" && (!dimension(c.Secondary) || c.Secondary == c.Primary) || c.DateGranularity != "year" && c.DateGranularity != "month" || c.Duplicate != "suffix" && c.Duplicate != "block" {
		return p, errors.New("无效的归档规则")
	}
	typeRules := DefaultArchiveTypeRules()
	if c.Primary == "type" || c.Secondary == "type" {
		if c.TypeRules != nil {
			typeRules = *c.TypeRules
		}
		normalized, err := NormalizeArchiveTypeRules(typeRules)
		if err != nil {
			return p, err
		}
		typeRules = normalized
		c.TypeRules = &typeRules
	} else {
		c.TypeRules = nil
	}
	for _, raw := range []string{c.Source, c.Target} {
		if strings.TrimSpace(raw) == "" {
			return p, errors.New("请选择来源和目标目录")
		}
		if err := CheckParents(raw); err != nil {
			return p, err
		}
	}
	source, err := Canonical(c.Source)
	if err != nil {
		return p, err
	}
	info, err := os.Lstat(source)
	if err != nil {
		return p, err
	}
	if !info.IsDir() || filepath.Dir(source) == source {
		return p, errors.New("请选择非磁盘根目录的普通来源目录")
	}
	target, err := ValidateTarget([]Source{{Path: source}}, c.Target)
	if err != nil {
		return p, err
	}
	if err = CheckParents(target); err != nil {
		return p, err
	}
	if info, err := os.Lstat(target); err == nil && !info.IsDir() {
		return p, errors.New("目标路径已被非目录项目占用")
	} else if err != nil && !os.IsNotExist(err) {
		return p, err
	}
	c.Source, c.Target = source, target
	p.Config = c
	scan := archiveScanner{}
	p.Existing, err = scan.targetEntries(ctx, target)
	if err != nil {
		return p, err
	}
	key := ProbeNameKey(target)
	occupied := map[string]bool{} // value is true only for reusable directories
	for i, e := range p.Existing {
		if err := CheckContext(ctx); err != nil {
			return p, err
		}
		occupied[key(e.Path)] = e.Dir && !e.Link
		if e.Dir {
			p.Existing[i].Size = 0
			p.Existing[i].Modified = 0
		}
	}
	files := []File{}
	err = scan.walk(ctx, source, func(path string, d fs.DirEntry) error {
		if err := CheckContext(ctx); err != nil {
			return err
		}
		if key(path) == key(target) {
			p.Excluded = append(p.Excluded, path+"（归档目标）")
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !c.Hidden && strings.HasPrefix(d.Name(), ".") {
			p.Excluded = append(p.Excluded, path+"（隐藏项目）")
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if !c.Recursive {
				p.Excluded = append(p.Excluded, path+"（未递归）")
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			p.Excluded = append(p.Excluded, path+"（链接或特殊文件）")
			return nil
		}
		files = append(files, File{Source: path, Size: info.Size(), Modified: info.ModTime().UnixNano(), info: info})
		return nil
	})
	if err != nil {
		return p, err
	}
	for _, f := range files {
		if err := CheckContext(ctx); err != nil {
			return p, err
		}
		folder := filepath.Join(target, archiveGroup(f, c.Primary, c.DateGranularity, typeRules))
		folders := []string{folder}
		if c.Secondary != "" {
			folder = filepath.Join(folder, archiveGroup(f, c.Secondary, c.DateGranularity, typeRules))
			folders = append(folders, folder)
		}
		for _, dir := range folders {
			if isDir, exists := occupied[key(dir)]; exists && !isDir {
				p.Issues = append(p.Issues, "归档目录被文件或链接占用："+dir)
			} else {
				occupied[key(dir)] = true
			}
		}
		name := filepath.Base(f.Source)
		if err := ValidName(name); err != nil {
			p.Issues = append(p.Issues, err.Error())
		}
		destination := filepath.Join(folder, name)
		if _, exists := occupied[key(destination)]; exists {
			if c.Duplicate == "block" {
				p.Issues = append(p.Issues, "目标重名："+destination)
			} else {
				ext := filepath.Ext(name)
				if ext == name {
					ext = ""
				}
				stem := strings.TrimSuffix(name, ext)
				for n := 2; ; n++ {
					if err := CheckContext(ctx); err != nil {
						return p, err
					}
					destination = filepath.Join(folder, fmt.Sprintf("%s__%d%s", stem, n, ext))
					if _, exists := occupied[key(destination)]; !exists {
						break
					}
				}
				f.Renamed = true
				p.Renamed++
			}
		}
		occupied[key(destination)] = false
		f.Target = destination
		f.Relative, _ = filepath.Rel(target, destination)
		p.Files = append(p.Files, f)
		p.Bytes += f.Size
	}
	if err := CheckSpace(ctx, &Plan{Config: Config{Target: target}, Files: p.Files}); err != nil {
		p.Issues = append(p.Issues, err.Error())
	}
	if err := CheckContext(ctx); err != nil {
		return p, err
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	sum := sha256.Sum256(encoded)
	p.ID = hex.EncodeToString(sum[:])
	return p, nil
}
