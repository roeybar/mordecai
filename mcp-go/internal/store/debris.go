package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// finishOpen runs only after this store's complete owner record is published.
// A failed inspection cannot return a usable store; removal is best-effort.
func finishOpen(s *Store) (*Store, error) {
	if err := s.cleanupDebris(); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

func (s *Store) cleanupDebris() error {
	now := s.now()
	entries, err := s.fs.ReadDir(s.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		claim := claimDebrisName(name)
		if !claim && !recordDebrisName(name) {
			continue
		}
		if err := s.removeOldDebris(filepath.Join(s.dir, name), claim, now); err != nil {
			return err
		}
	}
	wordsets := filepath.Join(s.dir, "wordsets")
	info, err := s.fs.Stat(wordsets)
	if err != nil {
		return err
	}
	if !plainDirectory(info) {
		return Error("store: record directory is not a plain directory")
	}
	entries, err = s.fs.ReadDir(wordsets)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".tmp-") {
			if err := s.removeOldDebris(filepath.Join(wordsets, entry.Name()), false, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func plainDirectory(info os.FileInfo) bool {
	return info.IsDir() && info.Mode()&(os.ModeSymlink|os.ModeIrregular) == 0
}

func claimDebrisName(name string) bool {
	if !strings.HasPrefix(name, ".claim-") {
		return false
	}
	suffix := strings.TrimPrefix(name, ".claim-")
	if len(suffix) < 1 || len(suffix) > 10 {
		return false
	}
	for _, c := range suffix {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func recordDebrisName(name string) bool {
	var token string
	switch {
	case strings.HasPrefix(name, ".stale-"):
		token = strings.TrimPrefix(name, ".stale-")
	case strings.HasPrefix(name, ".released-"):
		token = strings.TrimPrefix(name, ".released-")
	default:
		return false
	}
	if !strings.HasSuffix(token, ".json") {
		return false
	}
	token = strings.TrimSuffix(token, ".json")
	if len(token) != 32 {
		return false
	}
	for _, c := range token {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (s *Store) removeOldDebris(path string, claim bool, now time.Time) error {
	info, err := s.fs.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if now.Sub(info.ModTime()) <= 60*time.Second {
		return nil
	}
	if claim && plainDirectory(info) || !claim && info.Mode().IsRegular() {
		// Never recurse: an old claim containing a record is left for the user.
		_ = s.fs.Remove(path)
	}
	return nil
}
