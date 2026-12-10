package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
)

type textInput struct {
	Direction    lockmatch.Direction `json:"direction"`
	OutputNiqqud bool                `json:"output_niqqud"`
}

type textOutput struct {
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

func summarizeText(s string) textOutput {
	digest := sha256.Sum256([]byte(s))
	return textOutput{SHA256: hex.EncodeToString(digest[:]), Bytes: len(s)}
}

func TestText(t *testing.T) {
	t.Parallel()
	contract(t, "Text", func(in textInput, invalid []byte) (textOutput, error) {
		got, err := Text(in.Direction, in.OutputNiqqud)
		return summarizeText(got), err
	})
}

func TestError(t *testing.T) {
	t.Parallel()
	contract(t, "Error", func(in Error, invalid []byte) (string, error) {
		return in.Error(), nil
	})
}

func TestTextHashes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		text string
		want textOutput
	}{
		{"en2he-file", en2he, textOutput{"9c91c013adfcd57a64bf5f966ae8846447b811439bbfeb30b9dd5ba724add67f", 928}},
		{"he2en-file", he2en, textOutput{"2f1aa3add0554357e5192b02c271b3a059f30b31d4c92c485c284de21d411c0e", 767}},
		{"niqqud-file", niqqud, textOutput{"292fef1aaa656674e426df5182a08f8bdbe741a231ef7955805a6076fd25a5ff", 178}},
		{"work-file", work, textOutput{"7545cd487495ec7d077dd16eb2a0a6f43aa97f0b4db3792199d858390314a649", 532}},
		{"generic-template", GenericTemplate, textOutput{"d32d27505640a0b80a02eba36ab8967a287392e2c309ab113d3059fd3fedb589", 765}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := summarizeText(c.text); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
	for _, c := range []struct {
		name string
		in   textInput
		want textOutput
	}{
		{"en2he-niqqud", textInput{lockmatch.EnToHe(), true}, textOutput{"85ddadfd2374551f5545c03bbd5f036bb75334f43219c3e60b0aab6f0e91e65d", 1640}},
		{"en2he-bare", textInput{lockmatch.EnToHe(), false}, textOutput{"0ff4d086710647536be42af81d10458984fd3217b3c00bd6c27f910f2f3ccb2d", 1461}},
		{"he2en", textInput{lockmatch.HeToEn(), true}, textOutput{"93ee18581b41c3b6fd410f7b6c16a234f4d4586da3c4adca0c175288306be1e7", 1300}},
		{"generic", textInput{lockmatch.Direction{From: "el", To: "ru"}, true}, textOutput{"5b6c71105389538f908291ef8bedb4c127c51703ec124799bf8bcd5f176d99ee", 1298}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := Text(c.in.Direction, c.in.OutputNiqqud)
			if err != nil || summarizeText(got) != c.want {
				t.Fatalf("hash or byte length differs: %v", err)
			}
		})
	}
}

func TestNoOrphans(t *testing.T) {
	t.Parallel()
	checkOrphans(t, map[string]bool{"Text": true, "Error": true})
}
