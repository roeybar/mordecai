package store

import (
	"errors"
	"os"
	"runtime"
)

type fileSystem interface {
	Mkdir(name string) error
	MkdirTemp(dir, pattern string) (string, error)
	CreateExcl(name string) (writeFile, error)
	Rename(oldpath, newpath string) error
	Remove(name string) error
	RemoveAll(name string) error
	ReadFile(name string) ([]byte, error)
	ReadDir(name string) ([]os.DirEntry, error)
	Stat(name string) (os.FileInfo, error)
	SyncDir(dir string) error
}

type writeFile interface {
	Write([]byte) (int, error)
	Sync() error
	Close() error
}

type osFileSystem struct{}

func (osFileSystem) Mkdir(name string) error { return os.Mkdir(name, 0700) }

func (osFileSystem) MkdirTemp(dir, pattern string) (string, error) {
	return os.MkdirTemp(dir, pattern)
}

func (osFileSystem) CreateExcl(name string) (writeFile, error) {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func (osFileSystem) Rename(oldpath, newpath string) error { return os.Rename(oldpath, newpath) }

func (osFileSystem) Remove(name string) error { return os.Remove(name) }

func (osFileSystem) RemoveAll(name string) error { return os.RemoveAll(name) }

func (osFileSystem) ReadFile(name string) ([]byte, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (osFileSystem) ReadDir(name string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(name)
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// Stat deliberately does not follow links, including during debris cleanup.
func (osFileSystem) Stat(name string) (os.FileInfo, error) { return os.Lstat(name) }

func (osFileSystem) SyncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
