package core

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRollbackVerifiedCopyUsesExactDestination(t *testing.T) {
	ctx := context.Background()
	root, err := Canonical(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "current")
	target := filepath.Join(root, "original")
	if err := os.Mkdir(source, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(source, "empty"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "file"), []byte("verified content"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("file", filepath.Join(source, "link")); err != nil {
		t.Skip(err)
	}
	fingerprint, err := OperationFingerprint(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the exact same verified copy branch used after EXDEV, on a single test volume.
	uncertain, err := rollbackByCopy(ctx, source, target, fingerprint)
	if err != nil || uncertain {
		t.Fatal(uncertain, err)
	}
	if _, err = os.Stat(source); !os.IsNotExist(err) {
		t.Fatal("source remained", err)
	}
	data, err := os.ReadFile(filepath.Join(target, "file"))
	if err != nil || string(data) != "verified content" {
		t.Fatal(string(data), err)
	}
	if info, err := os.Stat(filepath.Join(target, "empty")); err != nil || !info.IsDir() {
		t.Fatal("empty directory lost", err)
	}
	if link, err := os.Readlink(filepath.Join(target, "link")); err != nil || link != "file" {
		t.Fatal("link lost", link, err)
	}
}

func TestRollbackCopyConflictAndCancellationPreserveSource(t *testing.T) {
	for _, failure := range []string{"conflict", "cancelled", "missing_parent", "changed"} {
		t.Run(failure, func(t *testing.T) {
			ctx := context.Background()
			root, err := Canonical(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(root, "current")
			target := filepath.Join(root, "original")
			if err := os.WriteFile(source, []byte("retained"), 0644); err != nil {
				t.Fatal(err)
			}
			fingerprint, err := OperationFingerprint(ctx, source)
			if err != nil {
				t.Fatal(err)
			}
			switch failure {
			case "conflict":
				if err = os.WriteFile(target, []byte("existing"), 0644); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			case "missing_parent":
				target = filepath.Join(root, "missing", "original")
			case "changed":
				if err = os.WriteFile(source, []byte("edited"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if _, err = rollbackByCopy(ctx, source, target, fingerprint); err == nil {
				t.Fatal("unsafe copy accepted")
			}
			if _, err = os.Stat(source); err != nil {
				t.Fatal("source removed", err)
			}
			if failure == "conflict" {
				data, err := os.ReadFile(target)
				if err != nil || string(data) != "existing" {
					t.Fatal("overwrote destination")
				}
			}
			if _, err = os.Stat(target + "__2"); !os.IsNotExist(err) {
				t.Fatal("invented an alternate target")
			}
		})
	}
}
