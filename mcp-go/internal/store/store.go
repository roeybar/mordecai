// Package store keeps the user's wordsets as one JSON file each, with one owner per data folder (docs/EXPOSITION.md section 1.4, intentional difference 3).
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

var ErrDataDir = errors.New("store: data folder must be an absolute path")
var ErrFolderBusy = errors.New("store: data folder is in use by another process")

// Error is an immutable store error.
type Error string

// Error returns the fixed error message.
func (e Error) Error() string { return string(e) }

// ErrExists refuses to replace an existing wordset identifier.
const ErrExists Error = "store: wordset id already exists"

// ErrClosed refuses all record operations after this store releases ownership.
const ErrClosed Error = "store: closed"

// Options supplies the data folder, clock, entropy and process-liveness probe.
type Options struct {
	Dir    string
	Now    func() time.Time
	Random io.Reader
	Alive  func(pid int) bool
}

// Store owns one data folder until Close releases its owner record.
type Store struct {
	dir      string
	now      func() time.Time
	random   io.Reader
	fs       fileSystem
	mu       sync.Mutex
	owner    ownerRecord
	closed   bool // Guarded by mu so operations cannot use a folder after ownership ends.
	released bool // Guarded by mu; a failed release is retried by a later Close.
}

// Open acquires the owner directory before cleaning old protocol debris.
func Open(o Options) (*Store, error) {
	if !filepath.IsAbs(o.Dir) {
		return nil, ErrDataDir
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Random == nil {
		o.Random = rand.Reader
	}
	if o.Alive == nil {
		o.Alive = processAlive
	}
	if err := os.MkdirAll(filepath.Join(o.Dir, "wordsets"), 0700); err != nil {
		return nil, err
	}
	var token [16]byte
	if _, err := io.ReadFull(o.Random, token[:]); err != nil {
		return nil, err
	}
	s := &Store{
		dir:    o.Dir,
		now:    o.Now,
		random: o.Random,
		fs:     osFileSystem{},
		owner:  ownerRecord{PID: os.Getpid(), Token: hex.EncodeToString(token[:])},
	}
	if err := acquireOwner(s.fs, s.dir, s.owner, o.Alive, time.Sleep); err != nil {
		return nil, err
	}
	return finishOpen(s)
}

// Close releases only this store's owner token and is idempotent.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.released {
		return nil
	}
	if err := releaseOwner(s.fs, s.dir, s.owner); err != nil {
		return err
	}
	s.released = true
	return nil
}

// Create writes one complete immutable record using the supplied clock and entropy.
func (s *Store) Create(in wordset.CreateInput) (wordset.Wordset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return wordset.Wordset{}, ErrClosed
	}
	var entropy [16]byte
	if _, err := io.ReadFull(s.random, entropy[:]); err != nil {
		return wordset.Wordset{}, fmt.Errorf("store: generate wordset id: %w", err)
	}
	id := wordset.NewID(entropy)
	w, err := wordset.Create(in, s.now().Unix(), id)
	if err != nil {
		return wordset.Wordset{}, err
	}
	entries := make([][]string, len(w.Pairs))
	for i, pair := range w.Pairs {
		entries[i] = []string{pair.A, pair.B}
	}
	data, err := json.Marshal(record{
		Format:    "mordecai-wordset/1",
		WordsetID: w.ID,
		JobID:     w.JobID,
		Languages: []string{w.Languages[0], w.Languages[1]},
		CreatedAt: w.CreatedAt,
		ExpiresAt: w.ExpiresAt,
		Entries:   entries,
	})
	if err != nil {
		return wordset.Wordset{}, fmt.Errorf("store: create %s: %w", id, err)
	}
	if _, err := s.fs.Stat(filepath.Join(s.dir, "wordsets", id+".json")); err == nil {
		return wordset.Wordset{}, ErrExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return wordset.Wordset{}, fmt.Errorf("store: create %s: %w", id, err)
	}
	if _, err := writeRecord(s.fs, s.dir, id, append(data, '\n'), s.random); err != nil {
		// A successful rename followed by SyncDir failure keeps the complete record.
		return wordset.Wordset{}, fmt.Errorf("store: create %s: %w", id, err)
	}
	return w, nil
}

// Get returns a live verified record, or the same unavailable error for bad, unknown or expired IDs.
func (s *Store) Get(id string) (wordset.Wordset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return wordset.Wordset{}, ErrClosed
	}
	if !wordset.ValidID(id) {
		return wordset.Wordset{}, wordset.ErrUnavailable
	}
	w, err := s.readRecord(id)
	if err != nil {
		return wordset.Wordset{}, err
	}
	if !w.Live(s.now().Unix()) {
		return wordset.Wordset{}, wordset.ErrUnavailable
	}
	return w, nil
}

// List returns verified live records by creation time descending, then ID ascending.
func (s *Store) List() ([]wordset.Wordset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrClosed
	}
	entries, err := s.fs.ReadDir(filepath.Join(s.dir, "wordsets"))
	if err != nil {
		return nil, err
	}
	result := make([]wordset.Wordset, 0)
	now := s.now().Unix()
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if !wordset.ValidID(id) {
			continue
		}
		w, err := s.readRecord(id)
		if err != nil {
			return nil, err
		}
		if w.Live(now) {
			result = append(result, w)
		}
	}
	slices.SortFunc(result, func(a, b wordset.Wordset) int {
		if a.CreatedAt > b.CreatedAt {
			return -1
		}
		if a.CreatedAt < b.CreatedAt {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return result, nil
}

// readRecord is called with mu held, so Close cannot release ownership mid-read.
func (s *Store) readRecord(id string) (wordset.Wordset, error) {
	data, err := s.fs.ReadFile(filepath.Join(s.dir, "wordsets", id+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return wordset.Wordset{}, wordset.ErrUnavailable
	}
	if err != nil {
		return wordset.Wordset{}, err
	}
	return decodeRecord(id, data)
}
