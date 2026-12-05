package auth

import (
	"strings"
	"testing"
	"time"
)

func TestPasswordHashRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("unexpected hash format: %s", hash)
	}
	if !VerifyPassword(hash, "correct horse battery staple") {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(hash, "wrong") {
		t.Fatal("wrong password accepted")
	}
	if VerifyPassword("not-a-hash", "anything") {
		t.Fatal("invalid hash accepted")
	}
}

func TestSessionCookie(t *testing.T) {
	secret := []byte("test-secret")
	value := SignSession(secret, "admin", time.Hour)
	sub, ok := VerifySession(secret, value)
	if !ok || sub != "admin" {
		t.Fatalf("session verify failed: %q %v", sub, ok)
	}
	if _, ok := VerifySession([]byte("other-secret"), value); ok {
		t.Fatal("wrong secret accepted")
	}
	if _, ok := VerifySession(secret, value+"x"); ok {
		t.Fatal("tampered value accepted")
	}
	expired := SignSession(secret, "admin", -time.Second)
	if _, ok := VerifySession(secret, expired); ok {
		t.Fatal("expired session accepted")
	}
}

func TestUUID(t *testing.T) {
	id := NewUUID()
	if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
		t.Fatalf("unexpected uuid: %s", id)
	}
	if NewUUID() == id {
		t.Fatal("uuid collision")
	}
}

func TestTokens(t *testing.T) {
	a, b := RandomToken(16), RandomToken(16)
	if a == "" || a == b {
		t.Fatal("tokens not random")
	}
	if len(HashToken("abc")) != 64 {
		t.Fatal("token hash should be sha256 hex")
	}
	if code := EnrollCode(); len(code) != 8 {
		t.Fatalf("unexpected code: %s", code)
	}
}
