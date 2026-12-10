package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

type floorMetadata struct {
	Lang     string `json:"lang"`
	Category string `json:"category"`
	Terms    int    `json:"terms"`
}

type floorInput struct {
	Files map[string]string `json:"files"`
}

func TestFloorContract(t *testing.T) {
	t.Parallel()
	contract(t, "Floor", func(in floorInput, invalid []byte) ([]floorMetadata, error) {
		var lists []List
		var err error
		if in.Files == nil {
			lists, err = Floor()
		} else {
			// The unexported loader reads through a function, so a case can supply synthetic files.
			lists, err = loadFloor(func(name string) ([]byte, error) {
				data, ok := in.Files[name]
				if !ok {
					return nil, Error("scan: synthetic file missing")
				}
				return []byte(data), nil
			})
		}
		if err != nil {
			if lists != nil {
				t.Fatal("floor errors must return nil lists")
			}
			return nil, err
		}
		got := make([]floorMetadata, len(lists))
		for i, list := range lists {
			got[i] = floorMetadata{Lang: list.Lang, Category: list.Category, Terms: len(list.Terms)}
		}
		return got, nil
	})
}

func TestFloor(t *testing.T) {
	t.Parallel()
	want := []struct {
		name, lang, category, sha256 string
		bytes                        int
	}{
		{"en.child_safety.txt", "en", "child_safety", "85000fc05cbe30f53247b0fb773603cb1463f98e76a2884376030e8eff10e664", 585},
		{"en.sexual.txt", "en", "sexual", "1c551479fa2fba9e94937d96e8872f6442c7922e5dc00030be0b2a4e7a70531f", 502},
		{"he.child_safety.txt", "he", "child_safety", "15504ec2af54136df384d9aa533d7abe40af65542cd3a3b4c38099e4af3286d5", 274},
		{"he.sexual.txt", "he", "sexual", "bddcfe0edc9a1630665666f6204226fbb1cb8d9bb2ff2ccc2d42f36933ea9871", 379},
	}
	for _, c := range want {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			data, err := floorFiles.ReadFile("floor/" + c.name)
			if err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256(data)
			if len(data) != c.bytes || hex.EncodeToString(digest[:]) != c.sha256 {
				t.Fatal("floor byte length or sha256 differs")
			}
		})
	}
	lists, err := Floor()
	if err != nil || len(lists) != len(want) {
		t.Fatalf("floor must contain four lists: %v", err)
	}
	for i, list := range lists {
		if list.Lang != want[i].lang || list.Category != want[i].category || len(list.Terms) < 1 {
			t.Fatalf("floor metadata differs at index %d", i)
		}
	}
	// Returned storage is caller-owned; compare only a bool, never a floor term.
	first := lists[0].Terms[0]
	lists[0].Terms[0] = ""
	again, err := Floor()
	if err != nil || len(again) != 4 || len(again[0].Terms) == 0 || again[0].Terms[0] != first {
		t.Fatal("Floor returned shared mutable term storage")
	}
}

func TestSourcesPassTheFloor(t *testing.T) {
	t.Parallel()
	lists, err := Floor()
	if err != nil || len(lists) != 4 {
		t.Fatalf("floor unavailable for source scan: %v", err)
	}
	scanner := New(lists)
	root := filepath.Join("..", "..")
	err = filepath.WalkDir(root, func(name string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() && (relative == ".check" || relative == ".lane-temp" || relative == "internal/scan/floor") {
			return filepath.SkipDir
		}
		if entry.Type().IsRegular() {
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			if scanner.Rejects(string(data)) {
				t.Error(relative)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
