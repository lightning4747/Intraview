package llm

import (
	"encoding/json"
	"testing"

	"github.com/bow/intraview/apps/api/internal/domain"
)

func FuzzParseAndValidateLLMJSON(f *testing.F) {
	f.Add("```json\n{\"verdict\":\"ok\",\"burnScore\":99,\"roasts\":[{\"section\":\"Summary\",\"quote\":\"x\",\"critique\":\"y\"}],\"closingNote\":\"z\"}\n```")
	f.Add(`{"summary":"Good","suggestions":[{"section":"Work","reason":"Why","before":"Old","after":"New"}]}`)
	f.Add(`{invalid json`)
	f.Add("")

	f.Fuzz(func(t *testing.T, raw string) {
		cleaned := stripCodeFences(raw)

		var roast domain.RoastResult
		if err := json.Unmarshal([]byte(cleaned), &roast); err == nil {
			if err := domain.ValidateRoastResult(&roast); err == nil {
				if roast.BurnScore < 1 || roast.BurnScore > 10 {
					t.Fatalf("burnScore out of range [1,10]: %d", roast.BurnScore)
				}
			}
		}

		var improve domain.ImproveResult
		if err := json.Unmarshal([]byte(cleaned), &improve); err == nil {
			_ = domain.ValidateImproveResult(&improve)
		}
	})
}
