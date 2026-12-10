package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tsic404/kos-sdk/packaging"

	"github.com/tsic404/kos-appstore/declaration"
)

// TestWrite__storesTheArchiveAndItsDigestUnderTheRequestedDirectory checks the
// build entry (KOSD-C-17): the command writes the archive the installer fetches
// and a digest sidecar that verifies that archive, both named after the package
// version.
func TestWrite__storesTheArchiveAndItsDigestUnderTheRequestedDirectory(t *testing.T) {
	directory := t.TempDir()
	if err := write(directory); err != nil {
		t.Fatalf("write the package: %v", err)
	}

	base := "kos-appstore-" + declaration.Version
	archive, err := os.ReadFile(filepath.Join(directory, base+".tar.gz"))
	if err != nil {
		t.Fatalf("read the archive: %v", err)
	}
	sidecar, err := os.ReadFile(filepath.Join(directory, base+".digest"))
	if err != nil {
		t.Fatalf("read the digest sidecar: %v", err)
	}
	built, err := packaging.Verify(archive, parseDigest(t, sidecar))
	if err != nil {
		t.Fatalf("the sidecar does not verify the archive: %v", err)
	}
	if string(sidecar) != built.Digest.String()+"\n" {
		t.Fatalf("sidecar = %q, want the archive digest and a newline", string(sidecar))
	}
}

// TestWrite__failsWhenTheOutputDirectoryCannotBeCreated checks that an output
// path that cannot become a directory is reported instead of silently writing
// nowhere.
func TestWrite__failsWhenTheOutputDirectoryCannotBeCreated(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("occupied"), 0o644); err != nil {
		t.Fatalf("create the blocking file: %v", err)
	}
	if err := write(filepath.Join(blocker, "nested")); err == nil {
		t.Fatal("write into a path under a regular file: want an error")
	}
}

// TestWrite__failsWhenTheArchivePathIsOccupiedByADirectory checks that a failed
// archive write is reported rather than continuing to a digest for a package
// that does not exist.
func TestWrite__failsWhenTheArchivePathIsOccupiedByADirectory(t *testing.T) {
	directory := t.TempDir()
	base := "kos-appstore-" + declaration.Version
	if err := os.Mkdir(filepath.Join(directory, base+".tar.gz"), 0o755); err != nil {
		t.Fatalf("occupy the archive path: %v", err)
	}
	if err := write(directory); err == nil {
		t.Fatal("write the archive over a directory: want an error")
	}
}

// TestWrite__failsWhenTheDigestPathIsOccupiedByADirectory checks that a failed
// digest write fails the build instead of leaving an unverifiable archive
// behind.
func TestWrite__failsWhenTheDigestPathIsOccupiedByADirectory(t *testing.T) {
	directory := t.TempDir()
	base := "kos-appstore-" + declaration.Version
	if err := os.Mkdir(filepath.Join(directory, base+".digest"), 0o755); err != nil {
		t.Fatalf("occupy the digest path: %v", err)
	}
	if err := write(directory); err == nil {
		t.Fatal("write the digest over a directory: want an error")
	}
}

// parseDigest reads the digest the sidecar carries without the trailing
// newline.
func parseDigest(t *testing.T, sidecar []byte) packaging.Digest {
	t.Helper()
	text := string(sidecar)
	if len(text) == 0 || text[len(text)-1] != '\n' {
		t.Fatalf("sidecar = %q, want one line ending in a newline", text)
	}
	return packaging.Digest(text[:len(text)-1])
}
