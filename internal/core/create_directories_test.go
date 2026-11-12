package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextDirectoriesFormatsAndBoundaries(t *testing.T) {
	root, err := Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	paths := "项目甲/01_需求资料\r\n项目甲/02_原始素材/图片\n项目甲/01_需求资料\n\n"
	tabs := "项目甲\n\t01_需求资料\n\t02_原始素材\n\t\t图片"
	var previous []string
	for _, input := range []struct{ text, format string }{{paths, "paths"}, {tabs, "tabs"}} {
		p, err := PlanTextDirectories(root, input.text, input.format)
		if err != nil || len(p.Issues) != 0 || p.Create != 4 || p.Existing != 0 {
			t.Fatalf("preview: %+v %v", p, err)
		}
		current := []string{}
		for _, item := range p.Items {
			current = append(current, item.Relative)
		}
		if previous != nil && strings.Join(previous, "\n") != strings.Join(current, "\n") {
			t.Fatal("formats disagree", previous, current)
		}
		previous = current
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatal("preview wrote files")
	}
	for _, input := range []struct{ text, format string }{
		{"../outside", "paths"}, {"/absolute", "paths"}, {"a//b", "paths"}, {"a/./b", "paths"}, {`C:\outside`, "paths"}, {"CON", "paths"},
		{"a\n\t\tjump", "tabs"}, {"a\n  spaces", "tabs"}, {"a\n\tb/c", "tabs"}, {"a\n\tb\\c", "tabs"}, {"a\n\tbad?", "tabs"},
	} {
		p, err := PlanTextDirectories(root, input.text, input.format)
		if err == nil && len(p.Issues) == 0 {
			t.Fatalf("unsafe text accepted: %q", input.text)
		}
	}
	for _, text := range []string{strings.Repeat("x", 1024*1024+1), strings.Repeat("a/", 32) + "a"} {
		p, err := PlanTextDirectories(root, text, "paths")
		if err == nil && len(p.Issues) == 0 {
			t.Fatal("limit not enforced")
		}
	}
}

func TestTextDirectoriesExistingConflictsAndExecution(t *testing.T) {
	root, _ := Canonical(t.TempDir())
	if err := os.Mkdir(filepath.Join(root, "已有"), 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "已有", "content.txt")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := PlanTextDirectories(root, "已有/child\n版本1.0", "paths")
	if err != nil || p.Create != 2 || p.Existing != 1 || len(p.Issues) != 0 {
		t.Fatalf("existing: %+v %v", p, err)
	}
	r := CreatePlannedDirectories(p)
	for _, item := range r.Items {
		if item.Error != "" {
			t.Fatal(item)
		}
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "keep" {
		t.Fatal("existing content changed")
	}
	p, _ = PlanTextDirectories(root, "已有/content.txt/child", "paths")
	if len(p.Issues) == 0 {
		t.Fatal("file conflict accepted")
	}
	if os.Symlink(filepath.Join(root, "已有"), filepath.Join(root, "link")) == nil {
		p, err = PlanTextDirectories(root, "link/child", "paths")
		if err == nil && len(p.Issues) == 0 {
			t.Fatal("link accepted")
		}
		if _, err = PlanTextDirectories(filepath.Join(root, "link"), "new", "paths"); err == nil {
			t.Fatal("linked root accepted")
		}
	}
	// A parent appearing after preview is a failed exclusive create; its children stay untouched.
	p, _ = PlanTextDirectories(root, "race/child\nindependent", "paths")
	if err := os.Mkdir(filepath.Join(root, "race"), 0755); err != nil {
		t.Fatal(err)
	}
	r = CreatePlannedDirectories(p)
	if len(r.Items) != 3 || r.Items[0].Error == "" || r.Items[1].Error == "" || r.Items[2].Error != "" {
		t.Fatalf("partial results: %+v", r)
	}
	if _, err = os.Stat(filepath.Join(root, "race", "child")); !os.IsNotExist(err) {
		t.Fatal("failed parent's child created")
	}
}

func TestTextDirectoriesInterleavedTree(t *testing.T) {
	root, _ := Canonical(t.TempDir())
	p, err := PlanTextDirectories(root, "甲/一\n乙/二\n甲/三/四", "paths")
	if err != nil || len(p.Issues) != 0 {
		t.Fatalf("preview: %+v %v", p, err)
	}
	var paths []string
	for _, item := range p.Items {
		paths = append(paths, item.Relative)
	}
	if got := strings.Join(paths, "\n"); got != "甲\n甲/一\n甲/三\n甲/三/四\n乙\n乙/二" {
		t.Fatalf("incorrect tree grouping: %s", got)
	}
}
