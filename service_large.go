package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"xfile/internal/search"
)

func (s *FileService) resultOwner(ctx context.Context) (string, error) {
	if callerName(ctx) == "feature-large" {
		return s.registeredSearchWindow(ctx, "feature-large")
	}
	return s.searchOwner(ctx)
}
func resolveResult(e *search.Engine, owner, id string) (search.Hit, error) {
	if strings.HasPrefix(owner, "feature-large:") {
		return e.ResolveLarge(owner, id)
	}
	return e.Resolve(owner, id)
}

// Avoid disk image inspection and capacity queries on the first paint.
func (s *FileService) LargeDisks(ctx context.Context) ([]Location, error) {
	if _, err := s.registeredSearchWindow(ctx, "feature-large"); err != nil {
		return nil, err
	}
	disks, err := localDisks()
	if err != nil {
		return nil, err
	}
	result := []Location{}
	for _, disk := range disks {
		if search.LocalSizeRoot(disk.Path) {
			result = append(result, disk)
		}
	}
	return result, nil
}

func (s *FileService) StartLargeSearch(ctx context.Context, request string, path string, refresh bool) (string, error) {
	owner, err := s.registeredSearchWindow(ctx, "feature-large")
	if err != nil {
		return "", err
	}
	n, err := strconv.ParseUint(request, 10, 53)
	if err != nil {
		return "", errors.New("搜索请求号无效")
	}
	var roots []string
	if path != "" {
		roots = []string{path}
	} else {
		disks, err := s.LargeDisks(ctx)
		if err != nil {
			return "", err
		}
		for _, disk := range disks {
			roots = append(roots, disk.Path)
		}
	}
	e, err := s.search()
	if err != nil {
		return "", err
	}
	// Recheck ownership without holding the shared service lock across disk I/O.
	done, err := s.windowJob(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	return e.StartLarge(owner, n, roots, refresh)
}
func (s *FileService) LargeSearchPage(ctx context.Context, session string, f search.LargeFilter, offset int, revision uint64) (search.LargePage, error) {
	owner, err := s.registeredSearchWindow(ctx, "feature-large")
	if err != nil {
		return search.LargePage{}, err
	}
	e, err := s.search()
	if err != nil {
		return search.LargePage{}, err
	}
	return e.LargeResults(owner, session, f, offset, revision)
}
func (s *FileService) StopLargeSearch(ctx context.Context, session string) error {
	owner, err := s.registeredSearchWindow(ctx, "feature-large")
	if err != nil {
		return err
	}
	e, err := s.search()
	if err != nil {
		return err
	}
	return e.StopLarge(owner, session)
}
