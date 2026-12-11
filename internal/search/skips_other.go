//go:build !darwin && !windows

package search

func defaultSkipRules(_ []Root) []SkipRule { return nil }
