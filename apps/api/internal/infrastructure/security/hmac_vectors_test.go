package security_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/bow/intraview/apps/api/internal/infrastructure/security"
)

type hmacFixture struct {
	Vectors []struct {
		Name              string `json:"name"`
		Secret            string `json:"secret"`
		Timestamp         int64  `json:"timestamp"`
		Method            string `json:"method"`
		Path              string `json:"path"`
		Body              string `json:"body"`
		ExpectedBodySHA   string `json:"expected_body_sha256"`
		ExpectedSignature string `json:"expected_signature"`
	} `json:"vectors"`
}

func TestHMAC_SharedCrossLanguageVectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "tests", "fixtures", "hmac_vectors.json"))
	if err != nil {
		t.Fatalf("read shared hmac vectors: %v", err)
	}
	var fx hmacFixture
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("parse shared hmac vectors: %v", err)
	}
	if len(fx.Vectors) == 0 {
		t.Fatal("expected at least one HMAC vector")
	}

	for _, v := range fx.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			sig, err := security.SignRequest(v.Secret, v.Timestamp, v.Method, v.Path, []byte(v.Body))
			if err != nil {
				t.Fatalf("SignRequest: %v", err)
			}
			if sig != v.ExpectedSignature {
				t.Fatalf("signature mismatch: got %s, want %s", sig, v.ExpectedSignature)
			}

			ts := time.Unix(v.Timestamp, 0).UTC()
			tsHeader := strconv.FormatInt(v.Timestamp, 10)
			if err := security.VerifyRequest(v.Secret, tsHeader, sig, v.Method, v.Path, []byte(v.Body), ts.Add(10*time.Second)); err != nil {
				t.Fatalf("VerifyRequest failed on shared vector: %v", err)
			}
		})
	}
}
