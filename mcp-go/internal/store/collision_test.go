package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWriteRecordTempCollisionPreservesExistingFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "wordsets", ".tmp-0001020304050607")
	mustWrite(t, path, []byte("another interrupted writer's bytes\n"))
	before := snapshot(t, dir, nil)
	renamed, err := writeRecord(osFileSystem{}, dir, "ws_"+oldToken, []byte("replacement\n"), bytes.NewReader([]byte{0, 1, 2, 3, 4, 5, 6, 7}))
	if renamed || !errors.Is(err, os.ErrExist) {
		t.Fatalf("temp collision: renamed=%v, error=%v", renamed, err)
	}
	if !reflect.DeepEqual(snapshot(t, dir, nil), before) {
		t.Fatal("failed exclusive create removed or changed a file it did not create")
	}
}
