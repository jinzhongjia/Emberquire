//! End-to-end encryption for sync payloads: XChaCha20-Poly1305 envelopes, a
//! master key wrapped under an Argon2id passphrase key. Wire-compatible with
//! the Go `internal/sync/crypto.go` (same AAD strings, Argon2id parameters
//! t=3 m=64MiB p=2, `base64(nonce + "." + ciphertext)` key blob).

use base64::{Engine as _, engine::general_purpose::STANDARD as B64};
use chacha20poly1305::{KeyInit, XChaCha20Poly1305, aead::{Aead, Payload}};
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

const NONCE_LEN: usize = 24;
const MASTER_AAD: &[u8] = b"emberquire/master-key";

#[derive(Debug, thiserror::Error)]
pub enum CryptoError {
    #[error("unsupported envelope version")]
    Version,
    #[error("bad envelope nonce")]
    Nonce,
    #[error("bad base64")]
    Base64,
    #[error("authentication failed (wrong key, passphrase or tampered data)")]
    Auth,
    #[error("bad wrapped-key encoding")]
    WrappedEncoding,
    #[error("key derivation failed")]
    Kdf,
    #[error("random source unavailable")]
    Random,
}

/// Wire form of one sealed payload: `{"v":1,"n":<b64 nonce>,"c":<b64 ct>}`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Envelope {
    pub v: u32,
    pub n: String,
    pub c: String,
}

/// A 256-bit AEAD key. `Debug` never prints key material.
pub struct Key(XChaCha20Poly1305);

impl std::fmt::Debug for Key {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("Key(<redacted>)")
    }
}

fn random<const N: usize>() -> Result<[u8; N], CryptoError> {
    let mut b = [0u8; N];
    getrandom::fill(&mut b).map_err(|_| CryptoError::Random)?;
    Ok(b)
}

impl Key {
    pub fn new(master: &[u8; 32]) -> Self {
        Key(XChaCha20Poly1305::new(master.into()))
    }

    pub fn seal(&self, aad: &[u8], plain: &[u8]) -> Result<Envelope, CryptoError> {
        let nonce = random::<NONCE_LEN>()?;
        let ct = self.0.encrypt((&nonce).into(), Payload { msg: plain, aad }).map_err(|_| CryptoError::Auth)?;
        Ok(Envelope { v: 1, n: B64.encode(nonce), c: B64.encode(ct) })
    }

    pub fn open(&self, env: &Envelope, aad: &[u8]) -> Result<Vec<u8>, CryptoError> {
        if env.v != 1 {
            return Err(CryptoError::Version);
        }
        let nonce = B64.decode(&env.n).map_err(|_| CryptoError::Nonce)?;
        let nonce: [u8; NONCE_LEN] = nonce.try_into().map_err(|_| CryptoError::Nonce)?;
        let ct = B64.decode(&env.c).map_err(|_| CryptoError::Base64)?;
        self.0.decrypt((&nonce).into(), Payload { msg: &ct, aad }).map_err(|_| CryptoError::Auth)
    }
}

/// Argon2id (t=3, m=64 MiB, p=2) → 32-byte key-encryption key.
pub fn derive_kek(passphrase: &[u8], salt: &[u8]) -> Result<[u8; 32], CryptoError> {
    derive_kek_with(passphrase, salt, 3, 64 * 1024, 2)
}

pub(crate) fn derive_kek_with(passphrase: &[u8], salt: &[u8], t: u32, m_kib: u32, p: u32) -> Result<[u8; 32], CryptoError> {
    let params = argon2::Params::new(m_kib, t, p, Some(32)).map_err(|_| CryptoError::Kdf)?;
    let a = argon2::Argon2::new(argon2::Algorithm::Argon2id, argon2::Version::V0x13, params);
    let mut out = [0u8; 32];
    a.hash_password_into(passphrase, salt, &mut out).map_err(|_| CryptoError::Kdf)?;
    Ok(out)
}

pub fn wrap_key(kek: &[u8; 32], master: &[u8; 32]) -> Result<Envelope, CryptoError> {
    Key::new(kek).seal(MASTER_AAD, master)
}

pub fn unwrap_key(kek: &[u8; 32], env: &Envelope) -> Result<[u8; 32], CryptoError> {
    let plain = Key::new(kek).open(env, MASTER_AAD)?;
    plain.try_into().map_err(|_| CryptoError::Auth)
}

pub fn generate_master_key() -> Result<[u8; 32], CryptoError> {
    random::<32>()
}

/// Public fingerprint stored beside the wrapped key so a wrong passphrase is
/// rejected without decrypting payloads.
pub fn key_check(master: &[u8]) -> String {
    let mut h = Sha256::new();
    h.update(b"emberquire/key-check");
    h.update(master);
    B64.encode(&h.finalize()[..16])
}

/// Flattens an envelope into the single-string `wrapped_key` field.
pub fn marshal_envelope(env: &Envelope) -> String {
    B64.encode(format!("{}.{}", env.n, env.c))
}

pub fn unmarshal_envelope(data: &str) -> Result<Envelope, CryptoError> {
    let raw = B64.decode(data).map_err(|_| CryptoError::Base64)?;
    let raw = String::from_utf8(raw).map_err(|_| CryptoError::WrappedEncoding)?;
    let (n, c) = raw.split_once('.').ok_or(CryptoError::WrappedEncoding)?;
    Ok(Envelope { v: 1, n: n.into(), c: c.into() })
}

/// What `/account/key` stores: everything needed to re-derive the master key
/// from the passphrase on a new device.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct KeyInfo {
    #[serde(default)]
    pub e2ee: i64,
    #[serde(default)]
    pub kdf_salt: String,
    #[serde(default)]
    pub wrapped_key: String,
    #[serde(default)]
    pub key_check: String,
}

/// Creates a fresh master key under `passphrase`; returns the key and the
/// record to `PUT /account/key`.
pub fn setup_e2ee(passphrase: &str) -> Result<([u8; 32], KeyInfo), CryptoError> {
    let master = generate_master_key()?;
    let salt = random::<16>()?;
    let kek = derive_kek(passphrase.as_bytes(), &salt)?;
    let wrapped = wrap_key(&kek, &master)?;
    Ok((master, KeyInfo {
        e2ee: 1,
        kdf_salt: B64.encode(salt),
        wrapped_key: marshal_envelope(&wrapped),
        key_check: key_check(&master),
    }))
}

/// Recovers the master key from a server record; verifies `key_check`.
pub fn unlock_e2ee(passphrase: &str, info: &KeyInfo) -> Result<[u8; 32], CryptoError> {
    let salt = B64.decode(&info.kdf_salt).map_err(|_| CryptoError::Base64)?;
    let kek = derive_kek(passphrase.as_bytes(), &salt)?;
    let master = unwrap_key(&kek, &unmarshal_envelope(&info.wrapped_key)?)?;
    if key_check(&master) != info.key_check {
        return Err(CryptoError::Auth);
    }
    Ok(master)
}

#[cfg(test)]
mod tests {
    use super::*;

    const MASTER: &[u8; 32] = b"0123456789abcdef0123456789abcdef";

    #[test]
    fn envelope_authenticity() {
        let key = Key::new(MASTER);
        let env = key.seal(b"op-1", b"payload").unwrap();
        assert_eq!(key.open(&env, b"op-1").unwrap(), b"payload");
        assert!(key.open(&env, b"op-2").is_err(), "wrong AAD");
        assert!(Key::new(b"fedcba9876543210fedcba9876543210").open(&env, b"op-1").is_err(), "wrong key");
        let mut ct = B64.decode(&env.c).unwrap();
        ct[0] ^= 0xff;
        assert!(key.open(&Envelope { c: B64.encode(ct), ..env.clone() }, b"op-1").is_err());
        let mut n = B64.decode(&env.n).unwrap();
        n[0] ^= 0xff;
        assert!(key.open(&Envelope { n: B64.encode(n), ..env.clone() }, b"op-1").is_err());
        assert!(key.open(&Envelope { v: 2, ..env }, b"op-1").is_err());
    }

    #[test]
    fn nonces_are_fresh() {
        let key = Key::new(MASTER);
        let mut seen = std::collections::HashSet::new();
        for _ in 0..64 {
            let e = key.seal(b"op", b"same").unwrap();
            assert!(seen.insert(e.n) && seen.insert(e.c));
        }
    }

    #[test]
    fn key_wrap_round_trip_and_wrong_passphrase() {
        let salt = b"0123456789abcdef";
        let master = generate_master_key().unwrap();
        let env = wrap_key(&derive_kek("口令".as_bytes(), salt).unwrap(), &master).unwrap();
        let back = unmarshal_envelope(&marshal_envelope(&env)).unwrap();
        assert_eq!((&back.n, &back.c), (&env.n, &env.c));
        assert_eq!(unwrap_key(&derive_kek("口令".as_bytes(), salt).unwrap(), &back).unwrap(), master);
        assert!(unwrap_key(&derive_kek("错".as_bytes(), salt).unwrap(), &back).is_err());
        assert!(unmarshal_envelope("!!!").is_err());
        assert_ne!(key_check(MASTER), key_check(b"fedcba9876543210fedcba9876543210"));
    }

    #[test]
    fn setup_then_unlock_on_second_device() {
        let (master, info) = setup_e2ee("correct horse").unwrap();
        assert_eq!(unlock_e2ee("correct horse", &info).unwrap(), master);
        assert!(unlock_e2ee("wrong", &info).is_err());
    }

    /// Cross-implementation vector: a blob produced by the Go implementation
    /// (generated by the Go internal/sync package) must
    /// open here. Argon2id uses the production parameters.
    #[test]
    fn opens_go_generated_envelope() {
        let kek = derive_kek_with(b"passphrase", b"0123456789abcdef", 3, 64 * 1024, 2).unwrap();
        let env = unmarshal_envelope(GO_WRAPPED).unwrap();
        assert_eq!(unwrap_key(&kek, &env).unwrap(), *MASTER);
        let key = Key::new(MASTER);
        let sealed = Envelope { v: 1, n: GO_N.into(), c: GO_C.into() };
        assert_eq!(key.open(&sealed, b"op-go").unwrap(), b"hello from go");
    }

    const GO_WRAPPED: &str = "cjhwaTVPb3oxUzdrUXdDb0pZZ1RMT1d5MkJXOW5udFMuWVE0QnRpaTFRTTRiODhpcHhOSW03VWVyMFBMbmRzbGtDWWJQTlR2R25MTzhZRzFLdGRhZE9OV1dGMUQ1NHpMcw==";
    const GO_N: &str = "QkzWk0YHcnTgj4N43u4yMrATL2WFnSM0";
    const GO_C: &str = "XibyL/Cda94qscjHSDjaqGVcmbOp7eRb1siqD4E=";
}
