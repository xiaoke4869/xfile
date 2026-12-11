package search

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func defaultSkipRules(roots []Root) []SkipRule {
	// KF_FLAG_DONT_VERIFY: obtaining known locations must not enumerate them.
	const dontVerify = 0x4000
	rules := []SkipRule{}
	system, err := windows.GetWindowsDirectory()
	if err == nil {
		rules = append(rules, preset(system, true))
		for _, name := range []string{"Boot", "Recovery", "PerfLogs"} {
			rules = append(rules, preset(filepath.Join(filepath.VolumeName(system)+`\`, name), true))
		}
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_ProgramFilesX64, windows.FOLDERID_UserProgramFiles} {
		if p, err := windows.KnownFolderPath(id, dontVerify); err == nil {
			rules = append(rules, preset(p, true))
		}
	}
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramData, windows.FOLDERID_LocalAppData, windows.FOLDERID_RoamingAppData, windows.FOLDERID_LocalAppDataLow} {
		if p, err := windows.KnownFolderPath(id, dontVerify); err == nil {
			rules = append(rules, preset(p, false))
		}
	}
	all := append([]Root{}, roots...)
	all = append(all, Suggestions()...)
	for _, r := range all {
		volume, err := volumeRoot(r.Path)
		if err != nil {
			volume = filepath.VolumeName(r.Path) + `\`
		}
		if filepath.VolumeName(volume) == "" || networkPath(r.Path) {
			continue
		}
		for _, name := range []string{"System Volume Information", "$RECYCLE.BIN"} {
			rules = append(rules, preset(filepath.Join(volume, name), true))
		}
	}
	return rules
}
