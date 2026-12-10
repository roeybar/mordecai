package lockmatch

// Side associates a term with its language.
type Side struct{ Lang, Term string }

// Pair contains terms in the order of the stored language pair.
type Pair struct{ A, B string }

// Lock is a pair oriented to the request's source and target languages.
type Lock struct{ Source, Target Side }

// Orient returns locks in stored order, failing closed for an invalid direction.
func Orient(langs [2]string, pairs []Pair, d Direction) ([]Lock, error) {
	if langs[0] == langs[1] || d.From == d.To {
		return []Lock{}, ErrSameLanguage
	}
	forward := d == (Direction{From: langs[0], To: langs[1]})
	reverse := d == (Direction{From: langs[1], To: langs[0]})
	if !forward && !reverse {
		return []Lock{}, ErrDirectionMismatch
	}
	locks := make([]Lock, 0, len(pairs))
	for _, p := range pairs {
		a := Side{Lang: langs[0], Term: p.A}
		b := Side{Lang: langs[1], Term: p.B}
		if forward {
			locks = append(locks, Lock{Source: a, Target: b})
		} else {
			locks = append(locks, Lock{Source: b, Target: a})
		}
	}
	return locks, nil
}
