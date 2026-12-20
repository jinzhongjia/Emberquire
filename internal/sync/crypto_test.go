package sync

import (
	"encoding/base64"
	"testing"
)

func TestEnvelopeAuthenticity(t *testing.T) {
	master := []byte("0123456789abcdef0123456789abcdef")
	key, err := NewKey(master)
	if err != nil {
		t.Fatal(err)
	}
	env, err := key.Seal([]byte("op-1"), []byte("payload"))
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := key.Open(env, []byte("op-1")); err != nil || string(plain) != "payload" {
		t.Fatalf("round trip: %q %v", plain, err)
	}
	// Wrong AAD (replays another op_id) must fail.
	if _, err := key.Open(env, []byte("op-2")); err == nil {
		t.Fatal("opened with wrong AAD")
	}
	// Wrong key must fail.
	other, _ := NewKey([]byte("fedcba9876543210fedcba9876543210"))
	if _, err := other.Open(env, []byte("op-1")); err == nil {
		t.Fatal("opened with wrong key")
	}
	// Tampered ciphertext / nonce / version must fail.
	cipherBytes, _ := base64.StdEncoding.DecodeString(env.C)
	cipherBytes[0] ^= 0xff
	tamperedC := env
	tamperedC.C = base64.StdEncoding.EncodeToString(cipherBytes)
	if _, err := key.Open(tamperedC, []byte("op-1")); err == nil {
		t.Fatal("opened tampered ciphertext")
	}
	nonceBytes, _ := base64.StdEncoding.DecodeString(env.N)
	nonceBytes[0] ^= 0xff
	tamperedN := env
	tamperedN.N = base64.StdEncoding.EncodeToString(nonceBytes)
	if _, err := key.Open(tamperedN, []byte("op-1")); err == nil {
		t.Fatal("opened tampered nonce")
	}
	badVersion := env
	badVersion.V = 2
	if _, err := key.Open(badVersion, []byte("op-1")); err == nil {
		t.Fatal("opened unsupported version")
	}
}

func TestEnvelopeNoncesAreFresh(t *testing.T) {
	key, _ := NewKey([]byte("0123456789abcdef0123456789abcdef"))
	seen := map[string]bool{}
	for i := 0; i < 64; i++ {
		env, err := key.Seal([]byte("op"), []byte("same plaintext"))
		if err != nil {
			t.Fatal(err)
		}
		if seen[env.N] || seen[env.C] {
			t.Fatal("nonce/ciphertext reused")
		}
		seen[env.N] = true
		seen[env.C] = true
	}
}

func TestKeyCheckAndWrappedEnvelope(t *testing.T) {
	a := []byte("0123456789abcdef0123456789abcdef")
	b := []byte("fedcba9876543210fedcba9876543210")
	if KeyCheck(a) == KeyCheck(b) {
		t.Fatal("key check collision")
	}
	kek := DeriveKEK([]byte("passphrase"), []byte("0123456789abcdef"))
	env, err := WrapKey(kek, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UnwrapKey(DeriveKEK([]byte("wrong"), []byte("0123456789abcdef")), env); err == nil {
		t.Fatal("wrong passphrase unwrapped key")
	}
	wire := MarshalEnvelope(env)
	back, err := UnmarshalEnvelope(wire)
	if err != nil || back.N != env.N || back.C != env.C {
		t.Fatalf("envelope round trip: %+v %v", back, err)
	}
	if _, err := UnmarshalEnvelope("!!!"); err == nil {
		t.Fatal("accepted malformed envelope")
	}
}
