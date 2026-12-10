package lockmatch

import (
	"strings"
	"testing"
)

func BenchmarkCheck100x2000(b *testing.B) {
	locks := make([]Lock, 100)
	for i := range locks {
		locks[i] = Lock{Source: Side{Lang: "en", Term: "Light"}, Target: Side{Lang: "he", Term: "\u05D0\u05D5\u05E8"}}
	}
	source := strings.Repeat("Light ", 333) + strings.Repeat("x", 2)
	translation := strings.Repeat("\u05D0\u05D5\u05E8 ", 500)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := Check(source, translation, locks)
		if err != nil || got.Landed != 100 {
			b.Fatalf("check=%#v error=%v", got, err)
		}
	}
}

func BenchmarkContainsLock(b *testing.B) {
	text := strings.Repeat("Light ", 333)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !ContainsLock(text, "Light", "en") {
			b.Fatal("lock missing")
		}
	}
}
