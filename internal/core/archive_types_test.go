package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArchiveTypeRulesNormalizationAndValidation(t *testing.T) {
	rules := ArchiveTypeRules{Categories: []ArchiveTypeCategory{{Name: "照片", Extensions: "JPG, .jpg，PNG\n.webp\tJPEG"}}, Other: "未分类", NoExtension: "无后缀"}
	normalized, err := NormalizeArchiveTypeRules(rules)
	if err != nil || normalized.Categories[0].Extensions != ".jpg .png .webp .jpeg" {
		t.Fatal(normalized, err)
	}
	if rules.Categories[0].Extensions != "JPG, .jpg，PNG\n.webp\tJPEG" {
		t.Fatal("normalization mutated draft")
	}
	for _, test := range []struct{ name, want string }{{"a.JPG", "照片"}, {"a.go", "未分类"}, {"README", "无后缀"}, {".ENV", "无后缀"}, {".env.local", "未分类"}} {
		if got := archiveGroup(File{Source: test.name}, "type", "month", normalized); got != test.want {
			t.Fatal(test, got)
		}
	}
	cases := []ArchiveTypeRules{
		{Categories: []ArchiveTypeCategory{{"照片", ".jpg"}, {"图片", "JPG"}}, Other: "其他", NoExtension: "无扩展名"},
		{Categories: []ArchiveTypeCategory{{"../outside", ".jpg"}}, Other: "其他", NoExtension: "无扩展名"},
		{Categories: []ArchiveTypeCategory{{"CON", ".jpg"}}, Other: "其他", NoExtension: "无扩展名"},
		{Categories: []ArchiveTypeCategory{{"其他", ".jpg"}}, Other: "其他", NoExtension: "无扩展名"},
		{Categories: []ArchiveTypeCategory{{"Photos", ".jpg"}, {"photos", ".png"}}, Other: "其他", NoExtension: "无扩展名"},
		{Categories: []ArchiveTypeCategory{{"照片", ""}}, Other: "其他", NoExtension: "无扩展名"},
		{Categories: []ArchiveTypeCategory{{"照片", ".tar.gz"}}, Other: "其他", NoExtension: "无扩展名"},
		{Categories: []ArchiveTypeCategory{{"照片", "*"}}, Other: "其他", NoExtension: "无扩展名"},
		{Categories: []ArchiveTypeCategory{{"照片", "../jpg"}}, Other: "其他", NoExtension: "无扩展名"},
		{Other: "", NoExtension: "无扩展名"}, {Other: "Other", NoExtension: "other"},
	}
	for _, bad := range cases {
		if _, err := NormalizeArchiveTypeRules(bad); err == nil {
			t.Fatalf("invalid rules accepted: %+v", bad)
		}
	}
}

func TestArchiveCustomTypeRulesPlanAndMove(t *testing.T) {
	c := archiveFixture(t)
	custom := ArchiveTypeRules{Categories: []ArchiveTypeCategory{{Name: "代码", Extensions: "go, JS"}}, Other: "剩余", NoExtension: "无后缀"}
	c.TypeRules = &custom
	for _, name := range []string{"a.go", "b.JS", "c.txt", "README"} {
		archiveWrite(t, filepath.Join(c.Source, name), name)
	}
	p := archivePlan(t, c)
	wants := map[string]string{"a.go": "代码", "b.JS": "代码", "c.txt": "剩余", "README": "无后缀"}
	for _, f := range p.Files {
		if filepath.Base(filepath.Dir(f.Target)) != wants[filepath.Base(f.Source)] {
			t.Fatal(f)
		}
	}
	if p.Config.TypeRules == nil || p.Config.TypeRules.Categories[0].Extensions != ".go .js" {
		t.Fatal(p.Config)
	}
	originalID := p.ID
	custom.Categories[0].Name = "源码"
	if archivePlan(t, c).ID == originalID {
		t.Fatal("rules absent from plan fingerprint")
	}
	custom.Categories[0].Name = "代码"
	task := archiveRun(t, context.Background(), p, func(Task) {})
	if task.Moved != 4 || task.Status != "succeeded" {
		t.Fatal(task)
	}
	for _, f := range p.Files {
		if _, err := os.Stat(f.Target); err != nil {
			t.Fatal(err)
		}
	}
	c.Primary = "date"
	c.Secondary = "type"
	archiveWrite(t, filepath.Join(c.Source, "new.go"), "code")
	for _, f := range archivePlan(t, c).Files {
		if !strings.Contains(f.Target, string(filepath.Separator)+"代码"+string(filepath.Separator)) {
			t.Fatal("secondary type ignored", f)
		}
	}
}
