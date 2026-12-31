//! Minimal OpenAI-compatible client for the reading assistant: chat (plain
//! and SSE streaming), embeddings with cosine top-k retrieval, structured
//! section summaries. Ports Go `internal/ai`.
//!
//! Security: the endpoint is user-configured, so requests go through
//! [`net::agent`] with the guarded resolver (no private / link-local /
//! metadata addresses, loopback allowed), HTTPS required for non-loopback
//! hosts, redirects off. The API key lives in a [`Secret`] and is only ever
//! written to the `Authorization` header; `Debug` and error text omit it.

use std::collections::HashMap;
use std::io::BufRead;
use std::time::Duration;

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

use crate::net::{self, NetError, Secret};

#[derive(Debug, thiserror::Error)]
pub enum AiError {
    #[error("{0}")]
    Config(&'static str),
    #[error(transparent)]
    Net(#[from] NetError),
    #[error("AI endpoint returned {status}: {body}")]
    Api { status: u16, body: String },
    #[error("{0}")]
    Reply(String),
}

#[derive(Debug, Clone, Default)]
pub struct Config {
    /// e.g. `https://api.openai.com/v1`
    pub base_url: String,
    pub api_key: Secret,
    pub model: String,
    /// Optional override of `model` for section summaries.
    pub summary_model: String,
    /// Enables RAG retrieval; empty means "current section only".
    pub embed_model: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Turn {
    pub role: String,
    pub content: String,
}

impl Turn {
    pub fn user(content: impl Into<String>) -> Self { Turn { role: "user".into(), content: content.into() } }
}

const SYSTEM_PROMPT: &str = "你是阅读助手 Emberquire AI。用中文简洁回答，引用用户提供的书籍内容作答；若上下文带节选编号，请用 [1] 这样的标记注明出处。";
const MAX_CONTEXT_BYTES: usize = 12_000;

/// Truncates to at most `max` bytes without splitting a UTF-8 character.
fn truncate_utf8(s: &str, max: usize) -> &str {
    if s.len() <= max {
        return s;
    }
    let mut end = max;
    while !s.is_char_boundary(end) {
        end -= 1;
    }
    &s[..end]
}

impl Config {
    fn endpoint(&self, path: &str) -> Result<String, AiError> {
        net::check_base_url(&self.base_url)?;
        Ok(format!("{}{}", self.base_url.trim_end_matches('/'), path))
    }

    fn post(&self, path: &str, body: &Value, timeout: Duration) -> Result<ureq::http::Response<ureq::Body>, AiError> {
        let req = ureq::http::Request::builder()
            .method("POST")
            .uri(self.endpoint(path)?)
            .header("Authorization", format!("Bearer {}", self.api_key.expose()))
            .header("Content-Type", "application/json")
            .body(serde_json::to_vec(body).map_err(NetError::from)?)
            .map_err(|e| NetError::Transport(e.to_string()))?;
        Ok(net::agent(timeout, true).run(req).map_err(|e| NetError::Transport(e.to_string()))?)
    }

    /// Embeds `inputs`; the result is index-aligned (missing items stay empty).
    pub fn embed(&self, inputs: &[String]) -> Result<Vec<Vec<f32>>, AiError> {
        if self.base_url.is_empty() || self.api_key.is_empty() || self.embed_model.is_empty() {
            return Err(AiError::Config("embedding model is not configured"));
        }
        let mut resp = self.post("/embeddings", &json!({ "model": self.embed_model, "input": inputs }), Duration::from_secs(120))?;
        let status = resp.status().as_u16();
        let text = net::read_limited(&mut resp, 64 << 20)?;
        if status != 200 {
            return Err(AiError::Api { status, body: net::snippet(&text) });
        }
        #[derive(Deserialize)]
        struct Item { #[serde(default)] index: i64, #[serde(default)] embedding: Vec<f32> }
        #[derive(Deserialize)]
        struct Out { #[serde(default)] data: Vec<Item> }
        let out: Out = serde_json::from_str(&text).map_err(NetError::from)?;
        let mut vecs = vec![Vec::new(); inputs.len()];
        for item in out.data {
            if let Ok(i) = usize::try_from(item.index) && i < vecs.len() {
                vecs[i] = item.embedding;
            }
        }
        Ok(vecs)
    }

    pub fn ask(&self, question: &str, context: &str) -> Result<String, AiError> {
        self.chat(context, &[Turn::user(question)])
    }

    pub fn chat(&self, context: &str, history: &[Turn]) -> Result<String, AiError> {
        self.chat_inner(context, history, None)
    }

    /// Like [`chat`](Self::chat) but calls `on_delta` for each streamed token.
    pub fn chat_stream(&self, context: &str, history: &[Turn], on_delta: &mut dyn FnMut(&str)) -> Result<String, AiError> {
        self.chat_inner(context, history, Some(on_delta))
    }

    fn chat_inner(&self, context: &str, history: &[Turn], on_delta: Option<&mut dyn FnMut(&str)>) -> Result<String, AiError> {
        if self.base_url.is_empty() || self.api_key.is_empty() || self.model.is_empty() {
            return Err(AiError::Config("configure the AI endpoint first"));
        }
        if history.is_empty() {
            return Err(AiError::Config("empty conversation"));
        }
        let mut messages = vec![json!({ "role": "system", "content": SYSTEM_PROMPT })];
        if !context.is_empty() {
            messages.push(json!({ "role": "user", "content": format!("书籍内容：\n{}", truncate_utf8(context, MAX_CONTEXT_BYTES)) }));
        }
        for t in history {
            let role = if ["user", "assistant", "system"].contains(&t.role.as_str()) { t.role.as_str() } else { "user" };
            messages.push(json!({ "role": role, "content": t.content }));
        }
        let body = json!({ "model": self.model, "messages": messages, "max_tokens": 1024, "stream": on_delta.is_some() });
        let mut resp = self.post("/chat/completions", &body, Duration::from_secs(60))?;
        let status = resp.status().as_u16();
        let is_sse = resp.headers().get("content-type").and_then(|v| v.to_str().ok()).is_some_and(|v| v.starts_with("text/event-stream"));
        if let (Some(on_delta), true, 200) = (on_delta, is_sse, status) {
            return read_sse(resp.body_mut().as_reader(), on_delta);
        }
        let text = net::read_limited(&mut resp, 4 << 20)?;
        if status != 200 {
            return Err(AiError::Api { status, body: net::snippet(&text) });
        }
        #[derive(Deserialize)]
        struct Msg { #[serde(default)] content: String }
        #[derive(Deserialize)]
        struct Choice { message: Msg }
        #[derive(Deserialize)]
        struct Out { #[serde(default)] choices: Vec<Choice> }
        let out: Out = serde_json::from_str(&text).map_err(NetError::from)?;
        match out.choices.into_iter().next() {
            Some(c) if !c.message.content.is_empty() => Ok(c.message.content),
            _ => Err(AiError::Reply("AI endpoint returned empty content".into())),
        }
    }

    /// Asks for a structured summary of `context` and parses it.
    pub fn summarize(&self, context: &str) -> Result<SectionSummary, AiError> {
        let prompt = "请总结上述书籍内容，只输出一个合法的 JSON 对象，不要输出代码块或额外文字。字段：summary（2-3 句摘要字符串）、key_points（3-5 条要点字符串数组）、terms（术语数组，每项含 term 与 def 字符串）、questions（2-3 个思考问题字符串数组）。";
        let mut cfg = self.clone();
        if !self.summary_model.trim().is_empty() {
            cfg.model = self.summary_model.trim().to_string();
        }
        let reply = cfg.chat(context, &[Turn::user(prompt)])?;
        parse_section_summary(&reply)
    }
}

/// Consumes an OpenAI-style event stream, calling `on_delta` per token.
fn read_sse(reader: impl std::io::Read, on_delta: &mut dyn FnMut(&str)) -> Result<String, AiError> {
    #[derive(Deserialize)]
    struct Delta { #[serde(default)] content: Option<String> }
    #[derive(Deserialize)]
    struct Choice { #[serde(default)] delta: Option<Delta> }
    #[derive(Deserialize)]
    struct Chunk { #[serde(default)] choices: Vec<Choice> }

    let mut reply = String::new();
    // Cap the whole stream so a hostile endpoint cannot feed unbounded data.
    let reader = std::io::BufReader::with_capacity(64 << 10, reader.take(16 << 20));
    for line in reader.split(b'\n') {
        let line = line.map_err(|e| AiError::Reply(format!("stream read failed: {e}")))?;
        let line = String::from_utf8_lossy(&line); // tolerate invalid UTF-8 like the Go client
        let Some(payload) = line.trim().strip_prefix("data:") else { continue };
        let payload = payload.trim();
        if payload == "[DONE]" {
            break;
        }
        if let Ok(chunk) = serde_json::from_str::<Chunk>(payload)
            && let Some(tok) = chunk.choices.first().and_then(|c| c.delta.as_ref()).and_then(|d| d.content.as_deref())
            && !tok.is_empty()
        {
            reply.push_str(tok);
            on_delta(tok);
        }
    }
    if reply.is_empty() {
        return Err(AiError::Reply("AI stream returned empty content".into()));
    }
    Ok(reply)
}

/// Cosine similarity of two vectors over their common prefix; 0 when either is all-zero.
fn cosine(query: &[f32], v: &[f32], qn: f64) -> Option<f64> {
    let (mut dot, mut vn) = (0f64, 0f64);
    for (a, b) in query.iter().zip(v) {
        dot += f64::from(*a) * f64::from(*b);
    }
    for b in v.iter().take(query.len()) {
        vn += f64::from(*b) * f64::from(*b);
    }
    (vn > 0.0).then(|| dot / (qn * vn.sqrt()))
}

/// Chunk IDs most similar to `query` (cosine, best first, at most `k`).
/// Ties break by ID so the order is deterministic.
pub fn top_k(query: &[f32], vectors: &HashMap<String, Vec<f32>>, k: usize) -> Vec<String> {
    let qn: f64 = query.iter().map(|v| f64::from(*v) * f64::from(*v)).sum();
    if qn == 0.0 {
        return Vec::new();
    }
    let qn = qn.sqrt();
    let mut scored: Vec<(f64, &String)> = vectors.iter().filter_map(|(id, v)| cosine(query, v, qn).map(|s| (s, id))).collect();
    scored.sort_by(|a, b| b.0.total_cmp(&a.0).then_with(|| a.1.cmp(b.1)));
    scored.into_iter().take(k).map(|(_, id)| id.clone()).collect()
}

/// Number of retrieved sections fed to the model as context.
pub const RAG_TOP_K: usize = 4;

#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize, Deserialize)]
pub struct SummaryTerm {
    #[serde(default)]
    pub term: String,
    #[serde(default)]
    pub def: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize, Deserialize)]
pub struct SectionSummary {
    #[serde(default)]
    pub summary: String,
    #[serde(default)]
    pub key_points: Vec<String>,
    #[serde(default)]
    pub terms: Vec<SummaryTerm>,
    #[serde(default)]
    pub questions: Vec<String>,
}

impl SectionSummary {
    pub fn is_empty(&self) -> bool {
        self.summary.trim().is_empty()
            && self.key_points.iter().all(|p| p.trim().is_empty())
            && self.terms.iter().all(|t| t.term.trim().is_empty() && t.def.trim().is_empty())
            && self.questions.iter().all(|q| q.trim().is_empty())
    }

    /// Compact Markdown note (same layout as the Go implementation).
    pub fn markdown(&self) -> String {
        let mut b = String::new();
        let section = |b: &mut String, title: &str| {
            if !b.is_empty() {
                b.push('\n');
            }
            b.push_str(&format!("**{title}**\n"));
        };
        let summary = self.summary.trim();
        if !summary.is_empty() {
            b.push_str(&format!("**摘要**：{summary}\n"));
        }
        let points: Vec<&str> = self.key_points.iter().map(|p| p.trim()).filter(|p| !p.is_empty()).collect();
        if !points.is_empty() {
            section(&mut b, "要点");
            points.iter().for_each(|p| b.push_str(&format!("- {p}\n")));
        }
        let terms: Vec<(&str, &str)> = self.terms.iter().map(|t| (t.term.trim(), t.def.trim())).filter(|(t, d)| !t.is_empty() || !d.is_empty()).collect();
        if !terms.is_empty() {
            section(&mut b, "术语");
            for (t, d) in terms {
                if t.is_empty() {
                    b.push_str(&format!("- {d}\n"));
                } else {
                    b.push_str(&format!("- **{t}**：{d}\n"));
                }
            }
        }
        let questions: Vec<&str> = self.questions.iter().map(|q| q.trim()).filter(|q| !q.is_empty()).collect();
        if !questions.is_empty() {
            section(&mut b, "思考题");
            questions.iter().for_each(|q| b.push_str(&format!("- {q}\n")));
        }
        b.trim().to_string()
    }
}

/// Decodes a model reply that should be a JSON object, tolerating code
/// fences and surrounding prose.
pub fn parse_section_summary(reply: &str) -> Result<SectionSummary, AiError> {
    let mut text = reply.trim();
    text = text.strip_prefix("```json").unwrap_or(text);
    text = text.strip_prefix("```").unwrap_or(text);
    text = text.strip_suffix("```").unwrap_or(text).trim();
    if let (Some(start), Some(end)) = (text.find('{'), text.rfind('}'))
        && end > start
    {
        text = &text[start..=end];
    }
    let out: SectionSummary = serde_json::from_str(text).map_err(|e| AiError::Reply(format!("failed to parse summary JSON: {e}")))?;
    if out.is_empty() {
        return Err(AiError::Reply("summary is empty".into()));
    }
    Ok(out)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Serves one canned response per request; records (path, headers, body).
    fn serve(responses: Vec<(&'static str, String)>) -> (String, std::sync::mpsc::Receiver<(String, String, String)>, std::thread::JoinHandle<()>) {
        let server = tiny_http::Server::http("127.0.0.1:0").unwrap();
        let url = format!("http://127.0.0.1:{}", server.server_addr().to_ip().unwrap().port());
        let (tx, rx) = std::sync::mpsc::channel();
        let h = std::thread::spawn(move || {
            for (ctype, body) in responses {
                let mut req = server.recv().unwrap();
                let mut b = String::new();
                req.as_reader().read_to_string(&mut b).unwrap();
                let auth = req.headers().iter().find(|h| h.field.equiv("Authorization")).map(|h| h.value.to_string()).unwrap_or_default();
                tx.send((req.url().to_string(), auth, b)).unwrap();
                let _ = req.respond(tiny_http::Response::from_string(body).with_header(format!("Content-Type: {ctype}").parse::<tiny_http::Header>().unwrap()));
            }
        });
        (url, rx, h)
    }

    fn cfg(url: &str) -> Config {
        Config { base_url: url.into(), api_key: Secret::new("k"), model: "m".into(), ..Default::default() }
    }

    #[test]
    fn ask_sends_bearer_and_context() {
        let (url, rx, h) = serve(vec![("application/json", r#"{"choices":[{"message":{"content":"答案"}}]}"#.into())]);
        assert_eq!(cfg(&url).ask("问", "上下文").unwrap(), "答案");
        let (path, auth, body) = rx.recv().unwrap();
        assert_eq!((path.as_str(), auth.as_str()), ("/chat/completions", "Bearer k"));
        assert!(body.contains("书籍内容：\\n上下文") && body.contains(r#""stream":false"#));
        h.join().unwrap();
        assert!(Config::default().ask("问", "").is_err());
    }

    #[test]
    fn embed_and_top_k() {
        let (url, rx, h) = serve(vec![("application/json", r#"{"data":[{"index":1,"embedding":[0,1]},{"index":0,"embedding":[1,0]}]}"#.into())]);
        let c = Config { embed_model: "e".into(), ..cfg(&url) };
        let vecs = c.embed(&["a".into(), "b".into()]).unwrap();
        assert_eq!(vecs, vec![vec![1.0, 0.0], vec![0.0, 1.0]], "index-aligned even when the server reorders");
        assert_eq!(rx.recv().unwrap().0, "/embeddings");
        h.join().unwrap();

        let vectors: HashMap<String, Vec<f32>> = [("x", vec![1.0, 0.0]), ("y", vec![0.0, 1.0]), ("z", vec![0.9, 0.1]), ("zero", vec![0.0, 0.0])]
            .into_iter().map(|(k, v)| (k.to_string(), v)).collect();
        assert_eq!(top_k(&vecs[0], &vectors, 1), ["x"]);
        assert_eq!(top_k(&vecs[0], &vectors, RAG_TOP_K), ["x", "z", "y"], "zero vectors are skipped, k is capped by candidates");
        assert!(top_k(&[0.0, 0.0], &vectors, 4).is_empty());
    }

    #[test]
    fn chat_stream_delivers_tokens() {
        let sse: String = ["你好", "，世界", "。"].iter().map(|t| format!("data: {}\n\n", json!({ "choices": [{ "delta": { "content": t } }] }))).collect::<String>() + "data: [DONE]\n\n";
        let (url, _rx, h) = serve(vec![("text/event-stream", sse)]);
        let mut tokens = Vec::new();
        let reply = cfg(&url).chat_stream("", &[Turn::user("hi")], &mut |t| tokens.push(t.to_string())).unwrap();
        assert_eq!((reply.as_str(), tokens.len()), ("你好，世界。", 3));
        h.join().unwrap();
    }

    #[test]
    fn summarize_uses_summary_model_and_parses_fenced_json() {
        let content = "```json\n{\"summary\":\"一段摘要\",\"key_points\":[\"要点一\",\" \"],\"terms\":[{\"term\":\"潮声\",\"def\":\"海浪的声音\"}],\"questions\":[\"为什么出发？\"]}\n```";
        let (url, rx, h) = serve(vec![("application/json", json!({ "choices": [{ "message": { "content": content } }] }).to_string())]);
        let c = Config { summary_model: "s".into(), ..cfg(&url) };
        let s = c.summarize("正文").unwrap();
        assert!(rx.recv().unwrap().2.contains(r#""model":"s""#));
        h.join().unwrap();
        assert_eq!((s.summary.as_str(), s.key_points.len(), s.terms[0].term.as_str()), ("一段摘要", 2, "潮声"));
        let md = s.markdown();
        for want in ["**摘要**：一段摘要", "**要点**", "- 要点一", "- **潮声**：海浪的声音", "- 为什么出发？"] {
            assert!(md.contains(want), "missing {want} in {md}");
        }
        assert!(parse_section_summary("不是 JSON").is_err());
        assert!(parse_section_summary(r#"{"summary":""}"#).is_err());
    }

    #[test]
    fn errors_never_contain_the_api_key() {
        let (url, _rx, h) = serve(vec![("application/json", r#"{"error":"bad key"}"#.into())]);
        let c = Config { api_key: Secret::new("sk-top-secret-123"), ..cfg(&url) };
        let err = c.ask("q", "").unwrap_err().to_string();
        assert!(err.contains("AI endpoint returned") && !err.contains("sk-top-secret"));
        assert!(!format!("{c:?}").contains("sk-top-secret"));
        h.join().unwrap();
    }

    #[test]
    fn context_truncation_respects_utf8() {
        let s = "书".repeat(5000); // 15000 bytes
        let t = truncate_utf8(&s, MAX_CONTEXT_BYTES);
        assert!(t.len() <= MAX_CONTEXT_BYTES && t.chars().all(|c| c == '书'));
    }

    #[test]
    fn ssrf_and_scheme_policy() {
        // Plain http to a non-loopback host is refused before any I/O.
        assert!(matches!(cfg("http://example.com/v1").ask("q", ""), Err(AiError::Net(NetError::InsecureScheme))));
        // A hostname resolving to a private address is refused at connect time.
        // `localhost` is allowed (loopback); a literal private IP is not.
        let err = cfg("https://10.0.0.5/v1").ask("q", "").unwrap_err().to_string();
        assert!(err.contains("not allowed") || err.contains("10.0.0.5"), "{err}");
        let err = cfg("https://169.254.169.254/v1").ask("q", "").unwrap_err().to_string();
        assert!(err.contains("not allowed") || err.contains("169.254"), "{err}");
    }

    #[test]
    fn redirects_are_not_followed() {
        let target = tiny_http::Server::http("127.0.0.1:0").unwrap();
        let target_url = format!("http://127.0.0.1:{}/steal", target.server_addr().to_ip().unwrap().port());
        let origin = tiny_http::Server::http("127.0.0.1:0").unwrap();
        let url = format!("http://127.0.0.1:{}", origin.server_addr().to_ip().unwrap().port());
        let h = std::thread::spawn(move || {
            let req = origin.recv().unwrap();
            let _ = req.respond(tiny_http::Response::from_string("").with_status_code(302).with_header(format!("Location: {target_url}").parse::<tiny_http::Header>().unwrap()));
        });
        let err = cfg(&url).ask("q", "").unwrap_err().to_string();
        assert!(err.contains("302"), "{err}");
        h.join().unwrap();
        assert!(target.recv_timeout(std::time::Duration::from_millis(300)).unwrap().is_none(), "the redirect target must never be contacted");
    }
}
