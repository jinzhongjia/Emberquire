package sync

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// Envelope is the wire form of one sealed op payload.
type Envelope struct {
	V int    `json:"v"`
	N string `json:"n"` // base64 nonce
	C string `json:"c"` // base64 ciphertext
}

// Key wraps an XChaCha20-Poly1305 AEAD derived from the master key.
type Key struct{ aead cipher.AEAD }

func NewKey(master []byte) (*Key, error) {
	aead, err := chacha20poly1305.NewX(master)
	return &Key{aead: aead}, err
}

func (k *Key) Seal(aad, plain []byte) (Envelope, error) {
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	if _, err := rand.Read(nonce); err != nil {
		return Envelope{}, err
	}
	return Envelope{
		V: 1,
		N: base64.StdEncoding.EncodeToString(nonce),
		C: base64.StdEncoding.EncodeToString(k.aead.Seal(nil, nonce, plain, aad)),
	}, nil
}

func (k *Key) Open(env Envelope, aad []byte) ([]byte, error) {
	if env.V != 1 {
		return nil, errors.New("unsupported envelope version")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.N)
	if err != nil || len(nonce) != chacha20poly1305.NonceSizeX {
		return nil, errors.New("bad envelope nonce")
	}
	ciphertext, err := base64.StdEncoding.DecodeString(env.C)
	if err != nil {
		return nil, err
	}
	return k.aead.Open(nil, nonce, ciphertext, aad)
}

// DeriveKEK runs Argon2id with the parameters from the design doc.
func DeriveKEK(passphrase, salt []byte) []byte {
	return argon2.IDKey(passphrase, salt, 3, 64*1024, 2, 32)
}

// WrapKey encrypts the master key under the passphrase-derived KEK.
func WrapKey(kek, master []byte) (Envelope, error) {
	k, err := NewKey(kek)
	if err != nil {
		return Envelope{}, err
	}
	return k.Seal([]byte("emberquire/master-key"), master)
}

// UnwrapKey recovers the master key; a wrong passphrase fails AEAD.
func UnwrapKey(kek []byte, env Envelope) ([]byte, error) {
	k, err := NewKey(kek)
	if err != nil {
		return nil, err
	}
	return k.Open(env, []byte("emberquire/master-key"))
}
