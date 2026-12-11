package search

import "slices"

const maxIndexedFiles = 50

// IndexedFile is a successfully published file update from live monitoring.
type IndexedFile struct {
	RootID    string `json:"rootID"`
	Path      string `json:"path"`
	IndexedAt int64  `json:"indexedAt"`
}

// Caller holds Engine.mu. Keep the latest update per file for this process only.
func (e *Engine) addIndexedFilesLocked(rootID string, paths []string) {
	for _, path := range paths {
		e.indexedFiles = slices.DeleteFunc(e.indexedFiles, func(file IndexedFile) bool {
			return file.Path == path
		})
		e.indexedFiles = append(e.indexedFiles, IndexedFile{RootID: rootID, Path: path, IndexedAt: nowMillis()})
		if len(e.indexedFiles) > maxIndexedFiles {
			e.indexedFiles = e.indexedFiles[len(e.indexedFiles)-maxIndexedFiles:]
		}
	}
}

// Only called after a directory was completely read and committed.
func (c *scanControl) addIndexedFiles(paths []string) {
	c.indexedFiles = append(c.indexedFiles, paths...)
	if len(c.indexedFiles) > maxIndexedFiles {
		c.indexedFiles = c.indexedFiles[len(c.indexedFiles)-maxIndexedFiles:]
	}
}
