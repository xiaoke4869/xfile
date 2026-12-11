package main

import "fmt"

type LocalDiskLocation struct {
	Location
	DiskImage bool `json:"diskImage"`
}

type diskImage struct {
	Device string   `json:"device"`
	Paths  []string `json:"paths"`
}

type LocalDiskDetails struct {
	Path          string `json:"path"`
	Name          string `json:"name"`
	CapacityKnown bool   `json:"capacityKnown"`
	TotalBytes    uint64 `json:"totalBytes"`
	FreeBytes     uint64 `json:"freeBytes"`
}

// LocalDisk reads metadata for one platform-specific disk root.
func (s *FileService) LocalDisk(path string) (LocalDiskDetails, error) {
	return localDisk(path)
}

func diskRoot(path string) (string, error) {
	if len(path) != 3 || path[1] != ':' || path[2] != '\\' {
		return "", fmt.Errorf("invalid drive root")
	}
	letter := path[0]
	if letter >= 'a' && letter <= 'z' {
		letter -= 'a' - 'A'
	}
	if letter < 'A' || letter > 'Z' {
		return "", fmt.Errorf("invalid drive letter")
	}
	return string(letter) + ":\\", nil
}

// LocalDisks lists Windows drive letters or visible local macOS volumes.
func (s *FileService) LocalDisks() ([]LocalDiskLocation, error) {
	disks, err := localDisks()
	if err != nil {
		return nil, err
	}
	// Unknown image metadata must not prevent browsing ordinary disks.
	images, _ := localDiskImages()
	imagePaths := map[string]bool{}
	for _, image := range images {
		for _, path := range image.Paths {
			imagePaths[path] = true
		}
	}
	result := make([]LocalDiskLocation, 0, len(disks))
	for _, disk := range disks {
		result = append(result, LocalDiskLocation{Location: disk, DiskImage: disk.Path != "/" && imagePaths[disk.Path]})
	}
	return result, nil
}

// EjectDiskImage only accepts a currently mounted disk image, never a physical disk.
func (s *FileService) EjectDiskImage(path string) ([]string, error) {
	if err := s.beginFileOperation(); err != nil {
		return nil, err
	}
	defer func() {
		s.mu.Lock()
		s.fileOperationRunning = false
		s.mu.Unlock()
		s.stateChanged()
	}()
	return ejectLocalDiskImage(path)
}

func diskLocations(mask uint32) []Location {
	locations := []Location{}
	for i := uint32(0); i < 26; i++ {
		if mask&(1<<i) != 0 {
			letter := string(rune('A' + i))
			locations = append(locations, Location{Name: "本地磁盘 (" + letter + ":)", Path: letter + ":\\"})
		}
	}
	return locations
}
