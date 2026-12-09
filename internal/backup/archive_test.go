package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"my-navs/internal/navigation"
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

func TestDirectoryBackupCleansSQLiteSnapshot(t *testing.T) {
	root, temp := t.TempDir(), t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	s, err := navigation.OpenSQLiteStore(filepath.Join(root, "navs.db"), filepath.Join(root, "navs.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Database().Close()
	b, err := New(s.Database(), root, root, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	reader, writer := io.Pipe()
	reader.Close()
	for _, test := range []struct {
		writer io.Writer
		fails  bool
	}{{io.Discard, false}, {writer, true}} {
		if err := b.writeDirectoryBackup(context.Background(), test.writer, root); (err != nil) != test.fails {
			t.Fatalf("fails=%v, got %v", test.fails, err)
		}
		if entries, err := os.ReadDir(temp); err != nil || len(entries) != 0 {
			t.Fatalf("temporary snapshot remains: %v, %v", entries, err)
		}
		if _, err := os.Stat(b.dbPath); err != nil {
			t.Fatal("source SQLite database must be kept:", err)
		}
	}
}
