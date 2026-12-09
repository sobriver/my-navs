package backup

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// writeBackupArchive writes a directory tree without buffering the archive.
func writeBackupArchive(dst io.Writer, source string) error {
	return writeBackupArchiveSnapshot(dst, source, "", "")
}

func writeBackupArchiveSnapshot(dst io.Writer, source, dbPath, snapshot string) error {
	root, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("备份路径不是目录: %s", root)
	}
	files, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer files.Close()
	name := filepath.Base(root)
	if name == "." || name == string(filepath.Separator) || strings.Contains(name, ":") {
		return fmt.Errorf("不能备份文件系统根目录")
	}
	gz := gzip.NewWriter(dst)
	tw := tar.NewWriter(gz)
	err = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if dbPath != "" && (path == dbPath+"-wal" || path == dbPath+"-shm" || path == dbPath+"-journal") {
			return nil
		}
		readPath := path
		if path == dbPath {
			readPath = snapshot
			info, err = os.Stat(snapshot)
			if err != nil {
				return err
			}
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		} else if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("不支持的文件类型: %s", path)
		}
		header, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(filepath.Join(name, rel))
		if info.IsDir() {
			header.Name += "/"
		}
		if err = tw.WriteHeader(header); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		var file *os.File
		if readPath == path {
			file, err = files.Open(rel)
		} else {
			file, err = os.Open(readPath)
		}
		if err != nil {
			return err
		}
		current, statErr := file.Stat()
		if statErr != nil || !os.SameFile(info, current) || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
			file.Close()
			return fmt.Errorf("归档期间文件发生变化: %s", path)
		}
		_, copyErr := io.CopyN(tw, file, info.Size())
		current, statErr = file.Stat()
		closeErr := file.Close()
		if copyErr != nil {
			return fmt.Errorf("读取 %s: %w", path, copyErr)
		}
		if statErr != nil || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
			return fmt.Errorf("归档期间文件发生变化: %s", path)
		}
		return closeErr
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func (b *Service) archive(source string) (func(io.Writer) error, func(), error) {
	if !withinBackupRoot(source, b.dbPath) {
		return func(w io.Writer) error { return writeBackupArchive(w, source) }, func() {}, nil
	}
	dir, err := os.MkdirTemp("", "my-navs-snapshot-*")
	if err != nil {
		return nil, nil, err
	}
	snapshot := filepath.Join(dir, "navs.db")
	cleanup := func() { _ = os.Remove(snapshot); _ = os.Remove(dir) }
	if withinBackupRoot(source, dir) {
		cleanup()
		return nil, nil, fmt.Errorf("SQLite 快照的临时目录必须位于备份源之外")
	}
	if _, err := b.db.Exec("VACUUM INTO ?", snapshot); err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("生成 SQLite 快照：%w", err)
	}
	return func(w io.Writer) error { return writeBackupArchiveSnapshot(w, source, b.dbPath, snapshot) }, cleanup, nil
}
