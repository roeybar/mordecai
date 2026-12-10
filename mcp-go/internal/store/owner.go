package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

type ownerRecord struct {
	PID   int    `json:"pid"`
	Token string `json:"token"`
}

func acquireOwner(fsys fileSystem, dir string, me ownerRecord, alive func(pid int) bool, sleep func(time.Duration)) error {
	claim, err := fsys.MkdirTemp(dir, ".claim-")
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			_ = fsys.RemoveAll(claim) // Only the unique claim made by this invocation.
		}
	}()
	data, err := json.Marshal(me)
	if err != nil {
		return err
	}
	f, err := fsys.CreateExcl(filepath.Join(claim, me.Token+".json"))
	if err != nil {
		return err
	}
	if err := writeSynced(f, append(data, '\n')); err != nil {
		return err
	}
	ownerDir := filepath.Join(dir, "mordecai-mcp.owner")
	delay, remaining := 25*time.Millisecond, 2*time.Second
	wait := func(round int) {
		if round == 7 || remaining == 0 {
			return
		}
		pause := min(delay, remaining)
		sleep(pause)
		remaining -= pause
		delay *= 2
	}
	for round := 0; round < 8; round++ {
		if fsys.Rename(claim, ownerDir) == nil {
			published = true
			return nil
		}
		entries, err := fsys.ReadDir(ownerDir)
		if transientOwnerError(err) {
			wait(round)
			continue
		}
		if err != nil {
			return ErrFolderBusy
		}
		if len(entries) == 0 {
			_ = fsys.Remove(ownerDir) // rmdir cannot remove a freshly published record.
			wait(round)
			continue
		}
		if len(entries) != 1 {
			return ErrFolderBusy
		}
		name := entries[0].Name()
		data, err := fsys.ReadFile(filepath.Join(ownerDir, name))
		if transientOwnerError(err) {
			wait(round)
			continue
		}
		if err != nil {
			return ErrFolderBusy
		}
		owner, ok := parseOwner(name, data)
		if !ok || owner.PID == me.PID || alive(owner.PID) {
			return ErrFolderBusy
		}
		stale := filepath.Join(dir, ".stale-"+me.Token+".json")
		if fsys.Rename(filepath.Join(ownerDir, name), stale) != nil {
			wait(round)
			continue
		}
		_ = fsys.Remove(stale)
		_ = fsys.Remove(ownerDir)
	}
	return ErrFolderBusy
}

func transientOwnerError(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(32))
}

func releaseOwner(fsys fileSystem, dir string, me ownerRecord) error {
	ownerDir := filepath.Join(dir, "mordecai-mcp.owner")
	released := filepath.Join(dir, ".released-"+me.Token+".json")
	err := fsys.Rename(filepath.Join(ownerDir, me.Token+".json"), released)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // Already gone: never inspect or touch another owner's token.
	}
	if err != nil {
		return err
	}
	_ = fsys.Remove(ownerDir)
	return fsys.Remove(released)
}

func parseOwner(name string, data []byte) (ownerRecord, bool) {
	var owner ownerRecord
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&owner) != nil || decoder.Decode(new(any)) != io.EOF || owner.PID <= 0 || len(owner.Token) != 32 || name != owner.Token+".json" {
		return ownerRecord{}, false
	}
	for _, c := range owner.Token {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return ownerRecord{}, false
		}
	}
	return owner, true
}
