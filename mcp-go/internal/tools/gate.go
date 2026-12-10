package tools

func gate(s Scanner, values []string, second func(string) string) bool {
	for _, value := range values {
		if s.Rejects(value) {
			return true
		}
	}
	for _, value := range values {
		if s.Rejects(second(value)) {
			return true
		}
	}
	return false
}
