package textnorm

import (
	"math/rand/v2"
	"os"
	"testing"
	"time"
)

func TestNFCDifferentialSeeded(t *testing.T) {
	t.Parallel()
	size := os.Getenv("MCPGO_STRESS")
	n := 0
	switch size {
	case "":
		t.Skip("stress: run through check stress")
	case "small":
		n = 2000
	case "full":
		n = 20000
	default:
		t.Fatalf("invalid MCPGO_STRESS: %q", size)
	}
	start := time.Now()
	alphabet := []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ\u0B47\u0B3E\u0DD9\u0DCF\u034F")
	for _, span := range [][2]rune{{0x0300, 0x036F}, {0x0591, 0x05C7}, {0x05D0, 0x05EA}, {0x1100, 0x1175}, {0x11A8, 0x11C2}} {
		for r := span[0]; r <= span[1]; r++ {
			alphabet = append(alphabet, r)
		}
	}
	rng := rand.New(rand.NewPCG(1, 1))
	for i := 0; i < n; i++ {
		rs := make([]rune, rng.IntN(41))
		for j := range rs {
			rs[j] = alphabet[rng.IntN(len(alphabet))]
		}
		assertNormalization(t, string(rs))
	}
	elapsed := time.Since(start)
	t.Logf("STRESS TestNFCDifferentialSeeded size=%s ops=%d wall_ms=%d ops_per_s=%.2f", size, n, elapsed.Milliseconds(), float64(n)/elapsed.Seconds())
}
