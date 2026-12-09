package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupArchiveTree(t *testing.T) {
	root := filepath.Join(t.TempDir(), "source")
	if err := os.MkdirAll(filepath.Join(root, ".hidden", "empty"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".hidden", "file"), []byte("content"), 0600); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := writeBackupArchive(&b, root); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(&b)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	seen := map[string]string{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		seen[h.Name] = string(data)
	}
	if seen["source/.hidden/file"] != "content" {
		t.Fatal(seen)
	}
	if _, ok := seen["source/.hidden/empty/"]; !ok {
		t.Fatal(seen)
	}
}
