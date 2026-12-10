package store

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

type record struct {
	Format    string     `json:"format"`
	WordsetID string     `json:"wordset_id"`
	JobID     string     `json:"job_id"`
	Languages []string   `json:"languages"`
	CreatedAt int64      `json:"created_at"`
	ExpiresAt int64      `json:"expires_at"`
	Entries   [][]string `json:"entries"`
}

// writeRecord reports publication so a later SyncDir failure cannot cause
// callers to discard a complete record that is already visible.
func writeRecord(fsys fileSystem, dir, id string, data []byte, random io.Reader) (renamed bool, err error) {
	var entropy [8]byte
	if _, err := io.ReadFull(random, entropy[:]); err != nil {
		return false, err
	}
	temp := filepath.Join(dir, "wordsets", ".tmp-"+hex.EncodeToString(entropy[:]))
	f, err := fsys.CreateExcl(temp)
	if err != nil {
		return false, err // We did not create this file; it is never ours to remove.
	}
	defer func() {
		if !renamed {
			_ = fsys.Remove(temp)
		}
	}()
	if err := writeSynced(f, data); err != nil {
		return false, err
	}
	target := filepath.Join(dir, "wordsets", id+".json")
	for attempt := 0; attempt < 3; attempt++ {
		err = fsys.Rename(temp, target)
		if err == nil {
			return true, fsys.SyncDir(filepath.Join(dir, "wordsets"))
		}
		if attempt < 2 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	return false, err
}

// writeSynced closes every successfully created file, including after a failed
// write or Sync. A short successful Write is still an incomplete record.
func writeSynced(f writeFile, data []byte) error {
	n, err := f.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func decodeRecord(id string, data []byte) (wordset.Wordset, error) {
	if !utf8.Valid(data) {
		return wordset.Wordset{}, fmt.Errorf("store: record %s: %w", id, wordset.ErrCorrupt)
	}
	var stored record
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&stored); err != nil {
		return wordset.Wordset{}, fmt.Errorf("store: record %s: %w", id, wordset.ErrCorrupt)
	}
	if decoder.Decode(new(any)) != io.EOF || stored.Format != "mordecai-wordset/1" || stored.WordsetID != id || len(stored.Languages) != 2 {
		return wordset.Wordset{}, fmt.Errorf("store: record %s: %w", id, wordset.ErrCorrupt)
	}
	pairs := make([]lockmatch.Pair, len(stored.Entries))
	for i, pair := range stored.Entries {
		if len(pair) != 2 {
			return wordset.Wordset{}, fmt.Errorf("store: record %s: %w", id, wordset.ErrCorrupt)
		}
		pairs[i] = lockmatch.Pair{A: pair[0], B: pair[1]}
	}
	w := wordset.Wordset{
		ID:        stored.WordsetID,
		JobID:     stored.JobID,
		Languages: [2]string{stored.Languages[0], stored.Languages[1]},
		CreatedAt: stored.CreatedAt,
		ExpiresAt: stored.ExpiresAt,
		Pairs:     pairs,
	}
	if err := wordset.Verify(w); err != nil {
		return wordset.Wordset{}, fmt.Errorf("store: record %s: %w", id, wordset.ErrCorrupt)
	}
	return w, nil
}
