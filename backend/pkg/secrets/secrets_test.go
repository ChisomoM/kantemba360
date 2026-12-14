package secrets

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"
)

func newKey(t *testing.T) string {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(k)
}

func TestRoundTrip(t *testing.T) {
	box, err := New(newKey(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{"", "EAAG-whatsapp-token", "ñ ✓ 漢字"} {
		ct, err := box.Encrypt(in)
		if err != nil {
			t.Fatal(err)
		}
		out, err := box.Decrypt(ct)
		if err != nil {
			t.Fatalf("decrypt %q: %v", in, err)
		}
		if out != in {
			t.Fatalf("got %q, want %q", out, in)
		}
	}
}

func TestEncryptIsRandomised(t *testing.T) {
	box, _ := New(newKey(t))
	a, _ := box.Encrypt("same")
	b, _ := box.Encrypt("same")
	if a == b {
		t.Fatal("two encryptions of the same value should differ")
	}
}

func TestRejectsTamperingAndWrongKey(t *testing.T) {
	box, _ := New(newKey(t))
	other, _ := New(newKey(t))
	ct, _ := box.Encrypt("secret")

	if _, err := other.Decrypt(ct); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("wrong key: got %v", err)
	}
	raw, _ := base64.StdEncoding.DecodeString(ct[len(prefixV1):])
	raw[len(raw)-1] ^= 1
	if _, err := box.Decrypt(prefixV1 + base64.StdEncoding.EncodeToString(raw)); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("tampered: got %v", err)
	}
	for _, bad := range []string{"", "secret", "v1:not-base64!", "v1:"} {
		if _, err := box.Decrypt(bad); !errors.Is(err, ErrInvalidCiphertext) {
			t.Fatalf("%q: got %v", bad, err)
		}
	}
}

func TestNewValidatesKey(t *testing.T) {
	for _, k := range []string{"", "not base64!", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		if _, err := New(k); err == nil {
			t.Fatalf("key %q should be rejected", k)
		}
	}
}
