//! Outbound HTTP policy shared by the sync client and the AI client.
//!
//! * `https` only; plaintext `http` is allowed solely for loopback hosts
//!   (local development, Ollama, `wrangler dev`).
//! * Redirects are never followed: a 3xx from a user-configured endpoint
//!   could otherwise bounce credentials to another host.
//! * For user-configured endpoints (the AI base URL) the resolver rejects
//!   addresses in private / link-local / metadata ranges, checked on the
//!   addresses the socket actually connects to, so DNS rebinding cannot slip
//!   past a pre-check (SSRF).
//! * Secrets are wrapped in [`Secret`], whose `Debug`/`Display` never print
//!   the value, and error bodies are truncated before they reach messages.

use std::net::{IpAddr, Ipv4Addr, Ipv6Addr};
use std::time::Duration;

use ureq::unversioned::resolver::{DefaultResolver, ResolvedSocketAddrs, Resolver};
use ureq::unversioned::transport::{DefaultConnector, NextTimeout};

#[derive(Debug, thiserror::Error)]
pub enum NetError {
    #[error("invalid server address")]
    BadUrl,
    #[error("server must use HTTPS (plain http is allowed for localhost only)")]
    InsecureScheme,
    #[error("address {0} is not allowed (private, link-local or metadata range)")]
    ForbiddenAddress(String),
    #[error("http {status}: {body}")]
    Http { status: u16, body: String },
    #[error("transport: {0}")]
    Transport(String),
    #[error("json: {0}")]
    Json(#[from] serde_json::Error),
}

impl NetError {
    pub fn status(&self) -> Option<u16> {
        match self {
            NetError::Http { status, .. } => Some(*status),
            _ => None,
        }
    }
}

/// A credential that cannot leak through `{:?}` / `{}` / logs.
#[derive(Clone, Default)]
pub struct Secret(String);

impl Secret {
    pub fn new(v: impl Into<String>) -> Self { Secret(v.into()) }
    pub fn expose(&self) -> &str { &self.0 }
    pub fn is_empty(&self) -> bool { self.0.is_empty() }
}
impl std::fmt::Debug for Secret {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result { f.write_str("Secret(<redacted>)") }
}
impl std::fmt::Display for Secret {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result { f.write_str("<redacted>") }
}

pub fn is_loopback_host(host: &str) -> bool {
    let h = host.trim_start_matches('[').trim_end_matches(']');
    h.eq_ignore_ascii_case("localhost") || h.parse::<IpAddr>().is_ok_and(|ip| ip.is_loopback())
}

/// Validates scheme/host of a configured base URL.
pub fn check_base_url(raw: &str) -> Result<(), NetError> {
    let uri: ureq::http::Uri = raw.parse().map_err(|_| NetError::BadUrl)?;
    let (Some(scheme), Some(host)) = (uri.scheme_str(), uri.host()) else { return Err(NetError::BadUrl) };
    match scheme {
        "https" => Ok(()),
        "http" if is_loopback_host(host) => Ok(()),
        "http" => Err(NetError::InsecureScheme),
        _ => Err(NetError::BadUrl),
    }
}

/// True for addresses an outbound request to a user-supplied host must not
/// reach: private, link-local (incl. cloud metadata 169.254.169.254),
/// CGNAT, unspecified, multicast, documentation, unique-local IPv6.
pub fn is_forbidden_ip(ip: IpAddr) -> bool {
    match ip {
        IpAddr::V4(v4) => forbidden_v4(v4),
        IpAddr::V6(v6) => {
            if let Some(v4) = v6.to_ipv4_mapped() {
                return forbidden_v4(v4);
            }
            forbidden_v6(v6)
        }
    }
}

fn forbidden_v4(ip: Ipv4Addr) -> bool {
    let o = ip.octets();
    ip.is_loopback()
        || ip.is_private()
        || ip.is_link_local()
        || ip.is_unspecified()
        || ip.is_broadcast()
        || ip.is_multicast()
        || ip.is_documentation()
        || (o[0] == 100 && (64..128).contains(&o[1])) // CGNAT 100.64/10
        || o[0] == 0
        || o[0] >= 240
}

fn forbidden_v6(ip: Ipv6Addr) -> bool {
    let s = ip.segments();
    ip.is_unspecified()
        || ip.is_multicast()
        || (s[0] & 0xfe00) == 0xfc00 // fc00::/7 unique local
        || (s[0] & 0xffc0) == 0xfe80 // fe80::/10 link local
        || ip.is_loopback()
        || (s[0] == 0x64 && s[1] == 0xff9b) // NAT64 64:ff9b::/96 (embeds an IPv4)
        || s[0] == 0x2002 // 6to4 (embeds an IPv4)
        || (s[0] == 0x2001 && s[1] == 0x0db8) // documentation
        || (s[..6] == [0; 6] && !ip.is_unspecified()) // IPv4-compatible ::a.b.c.d
}

/// Resolver that rejects forbidden addresses. Loopback is allowed only when
/// the *configured host* is itself a loopback literal / `localhost`; a public
/// name that resolves to 127.0.0.1 (DNS rebinding) is rejected.
#[derive(Debug, Default)]
struct GuardedResolver {
    inner: DefaultResolver,
}

impl Resolver for GuardedResolver {
    fn resolve(&self, uri: &ureq::http::Uri, config: &ureq::config::Config, timeout: NextTimeout) -> Result<ResolvedSocketAddrs, ureq::Error> {
        let host = uri.host().unwrap_or_default().to_string();
        let all = self.inner.resolve(uri, config, timeout)?;
        let loopback_host = is_loopback_host(&host);
        let mut ok = self.empty();
        for a in all.iter() {
            // `localhost` / 127.0.0.1 / ::1 may only resolve to loopback.
            let bad = if loopback_host { !a.ip().is_loopback() } else { is_forbidden_ip(a.ip()) };
            if bad {
                return Err(ureq::Error::Other(Box::new(NetError::ForbiddenAddress(a.ip().to_string()))));
            }
            ok.push(*a);
        }
        Ok(ok)
    }
}

/// An agent that never follows redirects and does not turn 4xx/5xx into
/// errors (callers read the status). `guard_addresses` enables the SSRF
/// resolver for user-configured endpoints.
pub fn agent(timeout: Duration, guard_addresses: bool) -> ureq::Agent {
    let config = ureq::Agent::config_builder()
        .timeout_global(Some(timeout))
        .max_redirects(0)
        .proxy(None) // a proxy would bypass the resolver guard (and the target-host check)
        .http_status_as_error(false)
        .build();
    if guard_addresses {
        ureq::Agent::with_parts(config, DefaultConnector::default(), GuardedResolver::default())
    } else {
        ureq::Agent::new_with_config(config)
    }
}

/// Reads at most `limit` bytes of a response body as text.
pub fn read_limited(resp: &mut ureq::http::Response<ureq::Body>, limit: u64) -> Result<String, NetError> {
    resp.body_mut().with_config().limit(limit).read_to_string().map_err(|e| NetError::Transport(e.to_string()))
}

/// Shortens an upstream error body for messages (never echoes request
/// headers; bodies from a server may still be long).
pub fn snippet(body: &str) -> String {
    body.chars().take(200).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn url_policy() {
        assert!(check_base_url("https://sync.example.com/v1").is_ok());
        assert!(check_base_url("http://localhost:8787").is_ok());
        assert!(check_base_url("http://127.0.0.1:8787").is_ok());
        assert!(check_base_url("http://[::1]:8787").is_ok());
        assert!(matches!(check_base_url("http://example.com"), Err(NetError::InsecureScheme)));
        assert!(matches!(check_base_url("ftp://example.com"), Err(NetError::BadUrl)));
        assert!(matches!(check_base_url("nonsense"), Err(NetError::BadUrl)));
    }

    #[test]
    fn forbidden_ranges() {
        for ip in ["127.0.0.1", "127.1.2.3", "::1", "::ffff:127.0.0.1", "64:ff9b::7f00:1", "2002:7f00:1::", "::7f00:1", "10.0.0.1", "192.168.1.1", "172.16.0.5", "169.254.169.254", "100.64.0.1", "0.0.0.0", "fc00::1", "fe80::1", "::ffff:10.0.0.1"] {
            assert!(is_forbidden_ip(ip.parse().unwrap()), "{ip}");
        }
        for ip in ["8.8.8.8", "1.1.1.1", "2606:4700::1111"] {
            assert!(!is_forbidden_ip(ip.parse().unwrap()), "{ip}");
        }
    }

    #[test]
    fn secret_never_prints() {
        let s = Secret::new("sk-very-secret");
        assert!(!format!("{s:?} {s}").contains("sk-very"));
    }
}
