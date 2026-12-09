package navigation

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSQLiteMigrationOnlyOnce(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "navs.json")
	database := filepath.Join(dir, "navs.db")
	if err := os.WriteFile(legacy, []byte(`{"version":7,"groups":[{"id":"g","name":"原有"}],"links":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenSQLiteStore(database, legacy)
	if err != nil {
		t.Fatal(err)
	}
	d := s.Snapshot()
	d.Groups[0].Name = "更新"
	if _, err := s.Replace(d, 7); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = OpenSQLiteStore(database, legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	got := s.Snapshot()
	if got.Version != 8 || got.Groups[0].Name != "更新" {
		t.Fatalf("重复导入旧数据: %+v", got)
	}
}
