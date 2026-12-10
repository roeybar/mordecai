package tools

import (
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/roeybar/mordecai/mcp-go/internal/textnorm"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
	"github.com/roeybar/mordecai/mcp-go/internal/work"
)

func makeWordset(d Deps, args json.RawMessage) *mcp.CallToolResult {
	a, err := parseMake(args)
	if err != nil {
		return Fail(CodeInvalidArguments)
	}
	fields := []string{a.JobID}
	if a.Correlation != nil {
		fields = append(fields, *a.Correlation)
	}
	for _, pair := range a.Entries {
		fields = append(fields, pair.A, pair.B)
	}
	if gate(d.Scanner, fields, wordset.Normalize) {
		return Fail(CodeContentRejected)
	}
	w, err := d.Store.Create(wordset.CreateInput{
		JobID:     a.JobID,
		Languages: a.Languages,
		Entries:   a.Entries,
		ExpiresIn: a.ExpiresIn,
	})
	if err != nil {
		return Fail(CodeStoreUnavail)
	}
	return succeed(map[string]any{
		"wordset_id":  w.ID,
		"job_id":      w.JobID,
		"entry_count": len(w.Pairs),
		"expires_at":  w.ExpiresAt,
	})
}

func translate(d Deps, args json.RawMessage) *mcp.CallToolResult {
	a, err := parseWork(args, false)
	if err != nil {
		return Fail(CodeInvalidArguments)
	}
	w, err := d.Store.Get(a.WordsetID)
	if err != nil {
		return storeFailure(err)
	}
	direction, err := work.ResolveDirection(a.Direction, w.Languages, a.Text)
	if err != nil {
		return Fail(CodeInvalidArguments)
	}
	if gate(d.Scanner, work.PrepareFields(w, a.Text, a.Context, a.Domain, a.Correlation), textnorm.NFC) {
		return Fail(CodeContentRejected)
	}
	prepared, err := work.Prepare(w, work.PrepareInput{
		Text:         a.Text,
		Context:      a.Context,
		Domain:       a.Domain,
		Direction:    direction,
		OutputNiqqud: a.OutputNiqqud,
	})
	if err != nil {
		return Fail(CodeWorkUnavail)
	}
	return succeed(prepared)
}

func checkTranslation(d Deps, args json.RawMessage) *mcp.CallToolResult {
	a, err := parseWork(args, true)
	if err != nil {
		return Fail(CodeInvalidArguments)
	}
	w, err := d.Store.Get(a.WordsetID)
	if err != nil {
		return storeFailure(err)
	}
	direction, err := work.ResolveDirection(a.Direction, w.Languages, a.Text)
	if err != nil {
		return Fail(CodeInvalidArguments)
	}
	if gate(d.Scanner, work.CheckFields(w, a.Text, a.Translation, a.Correlation), textnorm.NFC) {
		return Fail(CodeContentRejected)
	}
	checked, err := work.Check(w, work.CheckInput{Text: a.Text, Translation: a.Translation, Direction: direction})
	if err != nil {
		return Fail(CodeWorkUnavail)
	}
	return succeed(checked)
}

func listWordsets(d Deps, args json.RawMessage) *mcp.CallToolResult {
	if parseList(args) != nil {
		return Fail(CodeInvalidArguments)
	}
	wordsets, err := d.Store.List()
	if err != nil {
		return Fail(CodeStoreUnavail)
	}
	fields := make([]string, 0, len(wordsets))
	for _, w := range wordsets {
		fields = append(fields, w.JobID)
	}
	if gate(d.Scanner, fields, textnorm.NFC) {
		return Fail(CodeContentRejected)
	}
	truncated := len(wordsets) > 200
	if truncated {
		wordsets = wordsets[:200]
	}
	items := make([]map[string]any, 0, len(wordsets))
	for _, w := range wordsets {
		items = append(items, map[string]any{
			"wordset_id":  w.ID,
			"job_id":      w.JobID,
			"languages":   w.Languages,
			"entry_count": len(w.Pairs),
			"created_at":  w.CreatedAt,
			"expires_at":  w.ExpiresAt,
		})
	}
	return succeed(map[string]any{"wordsets": items, "truncated": truncated})
}

func readWordset(d Deps, args json.RawMessage) *mcp.CallToolResult {
	id, err := parseRead(args)
	if err != nil {
		return Fail(CodeInvalidArguments)
	}
	w, err := d.Store.Get(id)
	if err != nil {
		return storeFailure(err)
	}
	fields := []string{w.JobID}
	for _, pair := range w.Pairs {
		fields = append(fields, pair.A, pair.B)
	}
	if gate(d.Scanner, fields, textnorm.NFC) {
		return Fail(CodeContentRejected)
	}
	entries := make([]map[string]string, 0, len(w.Pairs))
	for _, pair := range w.Pairs {
		entries = append(entries, map[string]string{w.Languages[0]: pair.A, w.Languages[1]: pair.B})
	}
	return succeed(map[string]any{
		"wordset_id":  w.ID,
		"job_id":      w.JobID,
		"languages":   w.Languages,
		"created_at":  w.CreatedAt,
		"expires_at":  w.ExpiresAt,
		"entry_count": len(w.Pairs),
		"entries":     entries,
	})
}

func storeFailure(err error) *mcp.CallToolResult {
	if errors.Is(err, wordset.ErrUnavailable) {
		return Fail(CodeWordsetUnavail)
	}
	return Fail(CodeStoreUnavail)
}
