package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2Params are the parameters encoded in a password hash. The defaults
// follow the role specification: m=64 MiB, t=3, p=2, 16-byte salt, 32-byte key.
type Argon2Params struct {
	Memory      uint32
	Time        uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

// DefaultArgon2Params are used for every new password.
var DefaultArgon2Params = Argon2Params{
	Memory:      64 * 1024,
	Time:        3,
	Parallelism: 2,
	SaltLength:  16,
	KeyLength:   32,
}

var (
	// ErrInvalidHash means the encoded value is not a supported Argon2id hash.
	ErrInvalidHash = errors.New("invalid password hash")
	// ErrIncompatibleVersion means the hash uses a different Argon2 version.
	ErrIncompatibleVersion = errors.New("incompatible argon2 version")
)

// HashPassword derives an Argon2id hash and returns the encoded form
// $argon2id$v=19$m=65536,t=3,p=2$<salt>$<key>.
func HashPassword(password string) (string, error) {
	salt := make([]byte, DefaultArgon2Params.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	key := argon2.IDKey(
		[]byte(password),
		salt,
		DefaultArgon2Params.Time,
		DefaultArgon2Params.Memory,
		DefaultArgon2Params.Parallelism,
		DefaultArgon2Params.KeyLength,
	)
	encoded := fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		DefaultArgon2Params.Memory,
		DefaultArgon2Params.Time,
		DefaultArgon2Params.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	)
	return encoded, nil
}

// VerifyPassword checks password against an encoded Argon2id hash. It returns
// (false, nil) for a wrong password and an error only for a malformed or
// unsupported hash. Comparison is constant-time.
func VerifyPassword(password, encoded string) (bool, error) {
	params, salt, key, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}
	computed := argon2.IDKey(
		[]byte(password),
		salt,
		params.Time,
		params.Memory,
		params.Parallelism,
		uint32(len(key)),
	)
	return subtle.ConstantTimeCompare(computed, key) == 1, nil
}

func decodeHash(encoded string) (Argon2Params, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" {
		return Argon2Params{}, nil, nil, fmt.Errorf("%w: expected 6 parts", ErrInvalidHash)
	}
	if parts[1] != "argon2id" {
		return Argon2Params{}, nil, nil, fmt.Errorf("%w: algorithm %q", ErrInvalidHash, parts[1])
	}
	version, err := parsePrefixedUint(parts[2], "v=", 8)
	if err != nil {
		return Argon2Params{}, nil, nil, fmt.Errorf("%w: version", ErrInvalidHash)
	}
	if int(version) != argon2.Version {
		return Argon2Params{}, nil, nil, fmt.Errorf("%w: %d", ErrIncompatibleVersion, version)
	}
	params, err := parseArgon2Params(parts[3])
	if err != nil {
		return Argon2Params{}, nil, nil, err
	}
	// Salt and key lengths are fixed by this project and are not encoded in
	// the hash, so compare against the required sizes.
	params.SaltLength = 16
	params.KeyLength = 32
	if err := validateParams(params); err != nil {
		return Argon2Params{}, nil, nil, err
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return Argon2Params{}, nil, nil, fmt.Errorf("%w: salt encoding", ErrInvalidHash)
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return Argon2Params{}, nil, nil, fmt.Errorf("%w: key encoding", ErrInvalidHash)
	}
	if len(salt) != int(params.SaltLength) || len(key) != int(params.KeyLength) {
		return Argon2Params{}, nil, nil, fmt.Errorf("%w: salt or key length mismatch", ErrInvalidHash)
	}
	return params, salt, key, nil
}

func parsePrefixedUint(value, prefix string, bits int) (uint64, error) {
	if !strings.HasPrefix(value, prefix) {
		return 0, fmt.Errorf("%w: missing %s", ErrInvalidHash, prefix)
	}
	number, err := strconv.ParseUint(value[len(prefix):], 10, bits)
	if err != nil {
		return 0, fmt.Errorf("%w: %s value", ErrInvalidHash, prefix)
	}
	return number, nil
}

func parseArgon2Params(value string) (Argon2Params, error) {
	fields := strings.Split(value, ",")
	if len(fields) != 3 {
		return Argon2Params{}, fmt.Errorf("%w: expected three parameters", ErrInvalidHash)
	}
	memory, err := parsePrefixedUint(fields[0], "m=", 32)
	if err != nil {
		return Argon2Params{}, err
	}
	iterations, err := parsePrefixedUint(fields[1], "t=", 32)
	if err != nil {
		return Argon2Params{}, err
	}
	parallelism, err := parsePrefixedUint(fields[2], "p=", 8)
	if err != nil {
		return Argon2Params{}, err
	}
	return Argon2Params{
		Memory:      uint32(memory),
		Time:        uint32(iterations),
		Parallelism: uint8(parallelism),
	}, nil
}

// validateParams bounds values read from a stored hash so a tampered row cannot
// make verification allocate an unreasonable amount of memory.
func validateParams(p Argon2Params) error {
	if p.Memory < 8*1024 || p.Memory > 256*1024 {
		return fmt.Errorf("%w: memory parameter out of range", ErrInvalidHash)
	}
	if p.Time < 1 || p.Time > 10 {
		return fmt.Errorf("%w: time parameter out of range", ErrInvalidHash)
	}
	if p.Parallelism < 1 || p.Parallelism > 16 {
		return fmt.Errorf("%w: parallelism parameter out of range", ErrInvalidHash)
	}
	if p.SaltLength == 0 || p.SaltLength > 64 || p.KeyLength == 0 || p.KeyLength > 64 {
		return fmt.Errorf("%w: salt or key length out of range", ErrInvalidHash)
	}
	return nil
}
