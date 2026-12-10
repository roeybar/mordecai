package scan

import (
	"bytes"
	"reflect"
	"testing"
)

type parseInput struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

type parseOutput struct {
	List List `json:"list"`
	OK   bool `json:"ok"`
}

type probeInput struct {
	Lists []List   `json:"lists"`
	Texts []string `json:"texts"`
}

func TestError(t *testing.T) {
	t.Parallel()
	contract(t, "Error", func(in Error, invalid []byte) (string, error) {
		return in.Error(), nil
	})
}

func TestParseList(t *testing.T) {
	t.Parallel()
	contract(t, "ParseList", func(in parseInput, invalid []byte) (parseOutput, error) {
		data := []byte(in.Data)
		if len(invalid) > 0 {
			data = invalid
		}
		list, ok, err := ParseList(in.Name, data)
		return parseOutput{List: list, OK: ok}, err
	})
}

func TestNew(t *testing.T) {
	t.Parallel()
	contract(t, "New", func(in probeInput, invalid []byte) ([]bool, error) {
		scanner := New(in.Lists)
		got := make([]bool, len(in.Texts))
		for i, text := range in.Texts {
			got[i] = scanner.Rejects(text)
		}
		return got, nil
	})
}

func TestRejects(t *testing.T) {
	t.Parallel()
	contract(t, "Rejects", func(in probeInput, invalid []byte) ([]bool, error) {
		scanner := New(in.Lists)
		got := make([]bool, len(in.Texts))
		for i, text := range in.Texts {
			got[i] = scanner.Rejects(text)
		}
		return got, nil
	})
}

func TestRejectsEmpty(t *testing.T) {
	t.Parallel()
	scanner := New([]List{{Lang: "en", Category: "synthetic", Terms: []string{"zorvak"}}})
	if scanner.Rejects("") {
		t.Fatal("empty text was rejected")
	}
}

func TestOffRejectsNothing(t *testing.T) {
	t.Parallel()
	for _, lists := range [][]List{nil, {}} {
		scanner := New(lists)
		for _, text := range []string{
			"zorvak blint quor x.y",
			"\u05d6\u05e7\u05d6\u05e7 \u05d5\u05d6\u05e7",
			"\u03b6\u03bf\u03c1\u03b2\u03ac\u03ba zorvak",
			"\u043b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431",
			"",
		} {
			if scanner.Rejects(text) {
				t.Fatal("disabled filter rejected synthetic text")
			}
		}
	}
}

func TestInputsUnchanged(t *testing.T) {
	t.Parallel()
	data := []byte("  ZORVAK  \nblint quor\n")
	beforeData := bytes.Clone(data)
	if _, _, err := ParseList("en.synthetic.txt", data); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, beforeData) {
		t.Fatal("ParseList changed caller-owned bytes")
	}
	lists := []List{
		{Lang: "en", Category: "synthetic", Terms: []string{"zorvak"}},
		{Lang: "he", Category: "synthetic", Terms: []string{"\u05d6\u05e7\u05d6\u05e7"}},
	}
	before := []List{
		{Lang: "en", Category: "synthetic", Terms: []string{"zorvak"}},
		{Lang: "he", Category: "synthetic", Terms: []string{"\u05d6\u05e7\u05d6\u05e7"}},
	}
	scanner := New(lists)
	scanner.Rejects("zorvak")
	if !reflect.DeepEqual(lists, before) {
		t.Fatal("New or Rejects changed caller-owned lists")
	}
	lists[0].Terms[0] = "blint quor"
	lists[1].Terms[0] = "\u05d1\u05e7\u05d6\u05d1"
	if !scanner.Rejects("zorvak") || !scanner.Rejects("\u05d6\u05e7\u05d6\u05e7") ||
		scanner.Rejects("blint quor") || scanner.Rejects("\u05d1\u05e7\u05d6\u05d1") {
		t.Fatal("New retained caller-owned term storage")
	}
}

func TestNoOrphans(t *testing.T) {
	t.Parallel()
	checkOrphans(t, map[string]bool{
		"Error": true, "ParseList": true, "Floor": true, "New": true, "Rejects": true,
	})
}
