package assets_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tsic404/kos-appstore/assets"
)

// TestPackage__carriesEveryShippedFileUnderThePackageAssetPrefix checks the UI
// asset set the packer receives (KOSD-C-17, KOSD-C-73): every file in the
// assets directory travels under the packer's prefix, byte for byte, and no
// file the directory does not hold is invented. The expectation is read from
// disk independently of the embed the package uses.
func TestPackage__carriesEveryShippedFileUnderThePackageAssetPrefix(t *testing.T) {
	held, err := assets.Package()
	if err != nil {
		t.Fatalf("list the UI assets: %v", err)
	}

	onDisk, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read the assets directory: %v", err)
	}
	expected := map[string][]byte{}
	for _, entry := range onDisk {
		if entry.IsDir() || !slices.Contains([]string{".html", ".css", ".js", ".svg"}, filepath.Ext(entry.Name())) {
			continue
		}
		content, err := os.ReadFile(filepath.Join(".", entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		expected[assets.Prefix+entry.Name()] = content
	}
	if len(expected) == 0 {
		t.Fatal("the assets directory holds no file")
	}

	got := map[string][]byte{}
	for _, asset := range held {
		if _, seen := got[asset.Path]; seen {
			t.Fatalf("asset %s is carried twice", asset.Path)
		}
		got[asset.Path] = asset.Content
	}
	if len(got) != len(expected) {
		t.Fatalf("carried %d assets, the directory holds %d", len(got), len(expected))
	}
	paths := make([]string, 0, len(expected))
	for path := range expected {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		content, found := got[path]
		if !found {
			t.Errorf("asset %s is missing from the package", path)
			continue
		}
		if !bytes.Equal(content, expected[path]) {
			t.Errorf("asset %s differs from the file on disk", path)
		}
	}

	// The order is the packer's input order, so the digest does not depend on
	// directory enumeration order (SDK-C-4).
	for index, asset := range held {
		if index == 0 {
			continue
		}
		if held[index-1].Path > asset.Path {
			t.Fatalf("assets are not ordered by path: %s before %s", held[index-1].Path, asset.Path)
		}
	}
}
