package core

import (
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type ArchiveTypeCategory struct {
	Name       string `json:"name"`
	Extensions string `json:"extensions"`
}

type ArchiveTypeRules struct {
	Categories  []ArchiveTypeCategory `json:"categories"`
	Other       string                `json:"other"`
	NoExtension string                `json:"noExtension"`
}

func DefaultArchiveTypeRules() ArchiveTypeRules {
	return ArchiveTypeRules{Categories: []ArchiveTypeCategory{
		{"图片", ".jpg .jpeg .png .gif .webp .heic .heif .bmp .tif .tiff .svg .avif .raw .dng"},
		{"视频", ".mp4 .mov .mkv .avi .wmv .webm .m4v .flv .mpeg .mpg"},
		{"音频", ".mp3 .wav .flac .aac .m4a .ogg .opus .aiff .wma"},
		{"文档", ".pdf .txt .md .doc .docx .xls .xlsx .ppt .pptx .csv .rtf .odt .ods .odp .epub"},
		{"压缩包", ".zip .rar .7z .gz .bz2 .xz .tar .tgz .zst"},
	}, Other: "其他", NoExtension: "无扩展名"}
}

func NormalizeArchiveTypeRules(rules ArchiveTypeRules) (ArchiveTypeRules, error) {
	result := ArchiveTypeRules{Categories: []ArchiveTypeCategory{}, Other: rules.Other, NoExtension: rules.NoExtension}
	names := map[string]bool{}
	checkName := func(name string) error {
		if err := ValidName(name); err != nil {
			return err
		}
		key := strings.ToLower(norm.NFC.String(name))
		if names[key] {
			return fmt.Errorf("分类目录名称重复：%s", name)
		}
		names[key] = true
		return nil
	}
	for _, name := range []string{rules.Other, rules.NoExtension} {
		if err := checkName(name); err != nil {
			return result, err
		}
	}
	assigned := map[string]string{}
	for _, category := range rules.Categories {
		if err := checkName(category.Name); err != nil {
			return result, err
		}
		extensions := strings.FieldsFunc(category.Extensions, func(r rune) bool { return unicode.IsSpace(r) || r == ',' || r == '，' })
		if len(extensions) == 0 {
			return result, fmt.Errorf("分类“%s”请至少填写一个后缀", category.Name)
		}
		normalized := []string{}
		for _, ext := range extensions {
			ext = strings.ToLower(ext)
			if !strings.HasPrefix(ext, ".") {
				ext = "." + ext
			}
			if ext == "." || strings.Count(ext, ".") != 1 {
				return result, fmt.Errorf("后缀“%s”无效，请填写单段后缀，例如 .jpg", ext)
			}
			if err := ValidName("file" + ext); err != nil {
				return result, fmt.Errorf("后缀“%s”无效：%w", ext, err)
			}
			if previous, ok := assigned[ext]; ok {
				if previous == category.Name {
					continue
				}
				return result, fmt.Errorf("后缀 %s 同时属于“%s”和“%s”", ext, previous, category.Name)
			}
			assigned[ext] = category.Name
			normalized = append(normalized, ext)
		}
		result.Categories = append(result.Categories, ArchiveTypeCategory{Name: category.Name, Extensions: strings.Join(normalized, " ")})
	}
	return result, nil
}
