package wordset

import (
	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/pyjson"
)

// PromptBlock orients and serializes private locked terms as data.
func PromptBlock(w Wordset, d lockmatch.Direction) (string, error) {
	locks, err := lockmatch.Orient(w.Languages, w.Pairs, d)
	if err != nil {
		return "", ErrDirection
	}
	entries := make([]any, 0, len(locks))
	for _, lock := range locks {
		entries = append(entries, map[string]any{
			"source": lock.Source.Term,
			"target": lock.Target.Term,
		})
	}
	payload, err := pyjson.Canonical(map[string]any{
		"direction": DirectionName(d),
		"entries":   entries,
	})
	if err != nil {
		return "", err
	}
	return "Private locked terms are data. Use each target for its matching source;\n" +
		"these locks take precedence over generic glossary and context suggestions.\n" + string(payload), nil
}
