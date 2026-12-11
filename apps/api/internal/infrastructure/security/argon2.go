package security

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"

	"github.com/bow/intraview/apps/api/internal/domain"
)

const (
	argon2Time    uint32 = 1
	argon2Memory  uint32 = 64 * 1024 // 64 MiB
	argon2Threads uint8  = 4
	argon2KeyLen  uint32 = 32
	argon2SaltLen        = 16
)

// Argon2Hasher implements domain.PasswordHasher using Argon2id with a bounded
// concurrency semaphore so password hashing cannot OOM a 512 MiB container.
type Argon2Hasher struct {
	sem chan struct{}
}

// NewArgon2Hasher creates an Argon2id hasher with a concurrency limit of 2
// (or maxConcurrent if > 0).
func NewArgon2Hasher(maxConcurrent int) *Argon2Hasher {
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	return &Argon2Hasher{
		sem: make(chan struct{}, maxConcurrent),
	}
}

func (h *Argon2Hasher) acquire(ctx context.Context) error {
	if ctx.Err() != nil {
		return domain.ErrTooManyRequests
	}
	select {
	case h.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return domain.ErrTooManyRequests
	default:
		return domain.ErrTooManyRequests
	}
}

func (h *Argon2Hasher) release() {
	<-h.sem
}

// Hash hashes password with Argon2id (t=1, m=64MiB, p=4) and a 16-byte random salt.
func (h *Argon2Hasher) Hash(ctx context.Context, password string) (string, error) {
	if err := h.acquire(ctx); err != nil {
		return "", err
	}
	defer h.release()

	salt := make([]byte, argon2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}

	hash := argon2.IDKey([]byte(password), salt, argon2Time, argon2Memory, argon2Threads, argon2KeyLen)
	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argon2Memory, argon2Time, argon2Threads, b64Salt, b64Hash), nil
}

// Verify checks password against an encoded Argon2id PHC string in constant time.
func (h *Argon2Hasher) Verify(ctx context.Context, password, encodedHash string) (bool, error) {
	if err := h.acquire(ctx); err != nil {
		return false, err
	}
	defer h.release()

	t, m, p, salt, expectedHash, err := decodeArgon2Hash(encodedHash)
	if err != nil {
		return false, nil
	}

	actualHash := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(expectedHash)))
	if len(actualHash) != len(expectedHash) {
		return false, nil
	}
	return subtle.ConstantTimeCompare(actualHash, expectedHash) == 1, nil
}

func decodeArgon2Hash(encoded string) (t, m uint32, p uint8, salt, hash []byte, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2id format")
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return 0, 0, 0, nil, nil, errors.New("unsupported argon2id version")
	}

	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2id parameters")
	}
	if m == 0 || t == 0 || p == 0 {
		return 0, 0, 0, nil, nil, errors.New("invalid zero argon2id parameter")
	}

	salt, err = base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2id salt")
	}

	hash, err = base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) == 0 {
		return 0, 0, 0, nil, nil, errors.New("invalid argon2id hash")
	}

	return t, m, p, salt, hash, nil
}
