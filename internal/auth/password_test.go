package auth

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestHashPasswordAndVerify(t *testing.T) {
	encoded, err := HashPassword(testPassword)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("unexpected encoding: %q", encoded)
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 {
		t.Fatalf("encoded hash has %d parts, want 6", len(parts))
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		t.Fatalf("decode salt: %v", err)
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		t.Fatalf("decode key: %v", err)
	}
	if len(salt) != 16 {
		t.Errorf("salt length = %d, want 16", len(salt))
	}
	if len(key) != 32 {
		t.Errorf("key length = %d, want 32", len(key))
	}

	ok, err := VerifyPassword(testPassword, encoded)
	if err != nil || !ok {
		t.Fatalf("VerifyPassword(correct) = %v, %v; want true, nil", ok, err)
	}
	ok, err = VerifyPassword("wrong password", encoded)
	if err != nil {
		t.Fatalf("VerifyPassword(wrong) error: %v", err)
	}
	if ok {
		t.Fatal("VerifyPassword(wrong) = true, want false")
	}
}

func TestHashPasswordUsesRandomSalt(t *testing.T) {
	first, err := HashPassword(testPassword)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	second, err := HashPassword(testPassword)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if first == second {
		t.Fatal("two hashes of the same password are identical")
	}
}

func TestVerifyPasswordRejectsMalformedHashes(t *testing.T) {
	validSalt := base64.RawStdEncoding.EncodeToString([]byte("short-salt"))
	validKey := base64.RawStdEncoding.EncodeToString([]byte("short-key"))
	tests := map[string]string{
		"empty":              "",
		"plain text":         "not-a-hash",
		"wrong algorithm":    "$argon2i$v=19$m=65536,t=3,p=2$AAAA$BBBB",
		"wrong version":      "$argon2id$v=18$m=65536,t=3,p=2$AAAA$BBBB",
		"low memory":         "$argon2id$v=19$m=1,t=3,p=2$AAAA$BBBB",
		"zero time":          "$argon2id$v=19$m=65536,t=0,p=2$AAAA$BBBB",
		"zero parallelism":   "$argon2id$v=19$m=65536,t=3,p=0$AAAA$BBBB",
		"bad salt base64":    "$argon2id$v=19$m=65536,t=3,p=2$!!!!$BBBB",
		"bad key base64":     "$argon2id$v=19$m=65536,t=3,p=2$AAAA$!!!!",
		"wrong salt/key len": "$argon2id$v=19$m=65536,t=3,p=2$" + validSalt + "$" + validKey,
		"missing parts":      "$argon2id$v=19$m=65536,t=3,p=2$AAAA",
		"trailing junk":      "$argon2id$v=19$m=65536,t=3,p=2junk$AAAA$BBBB",
		"extra parameter":    "$argon2id$v=19$m=65536,t=3,p=2,x=1$AAAA$BBBB",
	}
	for name, encoded := range tests {
		t.Run(name, func(t *testing.T) {
			ok, err := VerifyPassword(testPassword, encoded)
			if ok {
				t.Fatal("VerifyPassword returned true for a malformed hash")
			}
			if err == nil {
				t.Fatal("VerifyPassword returned no error for a malformed hash")
			}
			if !errors.Is(err, ErrInvalidHash) && !errors.Is(err, ErrIncompatibleVersion) {
				t.Fatalf("error = %v, want ErrInvalidHash or ErrIncompatibleVersion", err)
			}
		})
	}
}

func TestValidatePasswordBoundaries(t *testing.T) {
	tests := []struct {
		length int
		want   bool
	}{
		{0, false},
		{11, false},
		{12, true},
		{128, true},
		{129, false},
	}
	for _, tc := range tests {
		err := ValidatePassword(strings.Repeat("x", tc.length))
		if (err == nil) != tc.want {
			t.Errorf("ValidatePassword(len=%d) error = %v, want valid=%v", tc.length, err, tc.want)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	tests := []struct {
		input string
		want  string
		ok    bool
	}{
		{" User@Example.ORG ", "user@example.org", true},
		{"user+tag@example.org", "user+tag@example.org", true},
		{"no-at-sign", "", false},
		{"user@@example.org", "", false},
		{"User <user@example.org>", "", false},
		{"", "", false},
	}
	for _, tc := range tests {
		got, err := NormalizeEmail(tc.input)
		if (err == nil) != tc.ok {
			t.Errorf("NormalizeEmail(%q) error = %v, want ok=%v", tc.input, err, tc.ok)
			continue
		}
		if tc.ok && got != tc.want {
			t.Errorf("NormalizeEmail(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
