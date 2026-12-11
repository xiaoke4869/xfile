package search

import (
	"os"
	"path/filepath"
)

func defaultSkipRules(_ []Root) []SkipRule {
	paths := []string{"/System", "/Applications", "/Library", "/bin", "/sbin", "/usr", "/dev", "/private/etc", "/private/tmp", "/private/var", "/opt/homebrew", "/opt/local"}
	rules := make([]SkipRule, 0, len(paths)+2)
	for _, p := range paths {
		rules = append(rules, preset(p, true))
	}
	if home, err := os.UserHomeDir(); err == nil {
		rules = append(rules, preset(filepath.Join(home, "Applications"), true), preset(filepath.Join(home, "Library"), false))
	}
	return rules
}
