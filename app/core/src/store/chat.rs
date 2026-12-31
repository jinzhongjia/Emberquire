//! AI conversations and messages (Go `conversations.go`).

use rusqlite::params;

use super::*;
use crate::model::{Citation, Conversation, Message};

fn encode_citations(citations: &[Citation]) -> Result<String> {
    if citations.is_empty() {
        Ok("[]".into())
    } else {
        Ok(serde_json::to_string(citations)?)
    }
}

impl Store {
    pub fn create_conversation(&mut self, book_id: &str, title: &str) -> Result<Conversation> {
        let conv = Conversation {
            id: new_id(),
            book_id: book_id.into(),
            title: title.into(),
            created_at: now_ms(),
        };
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "INSERT INTO conversations (id, book_id, title, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5)",
            params![conv.id, book_id, title, hlc, conv.created_at],
        )?;
        record_upsert(&tx, "conversation", &conv.id, &hlc, &conv)?;
        tx.commit()?;
        Ok(conv)
    }

    pub fn conversations(&self, book_id: &str) -> Result<Vec<Conversation>> {
        let mut stmt = self.db.prepare(
            "SELECT id, COALESCE(book_id, ''), title, created_at FROM conversations WHERE book_id = ?1 AND deleted = 0 ORDER BY created_at, id",
        )?;
        let rows = stmt.query_map([book_id], |r| {
            Ok(Conversation {
                id: r.get(0)?,
                book_id: r.get(1)?,
                title: r.get(2)?,
                created_at: r.get(3)?,
            })
        })?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// The first conversation of a book, creating one when none exists (the
    /// AI panel uses a single thread per book).
    pub fn ensure_conversation(&mut self, book_id: &str, title: &str) -> Result<Conversation> {
        match self.conversations(book_id)?.into_iter().next() {
            Some(conv) => Ok(conv),
            None => self.create_conversation(book_id, title),
        }
    }

    /// Appends a message; an empty id / zero time are filled in.
    pub fn add_message(&mut self, mut msg: Message) -> Result<Message> {
        if msg.id.is_empty() {
            msg.id = new_id();
        }
        if msg.created_at <= 0 {
            msg.created_at = now_ms();
        }
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        tx.execute(
            "INSERT INTO messages (id, conversation_id, role, content, citations, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)",
            params![msg.id, msg.conversation_id, msg.role, msg.content, encode_citations(&msg.citations)?, hlc, msg.created_at],
        )?;
        record_upsert(&tx, "message", &msg.id, &hlc, &msg)?;
        tx.commit()?;
        Ok(msg)
    }

    pub fn messages(&self, conversation_id: &str) -> Result<Vec<Message>> {
        let mut stmt = self.db.prepare(
            "SELECT id, conversation_id, role, content, citations, created_at FROM messages WHERE conversation_id = ?1 AND deleted = 0 ORDER BY created_at, id",
        )?;
        let rows = stmt.query_map([conversation_id], |r| {
            let raw: String = r.get(4)?;
            Ok(Message {
                id: r.get(0)?,
                conversation_id: r.get(1)?,
                role: r.get(2)?,
                content: r.get(3)?,
                citations: serde_json::from_str(&raw).unwrap_or_default(),
                created_at: r.get(5)?,
            })
        })?;
        Ok(rows.collect::<std::result::Result<_, _>>()?)
    }

    /// Tombstones a conversation and every live message in it so the removal
    /// propagates to other devices.
    pub fn delete_conversation(&mut self, id: &str) -> Result<()> {
        let tx = self.db.transaction()?;
        let hlc = revision(&tx)?;
        expect_changed(tx.execute(
            "UPDATE conversations SET deleted = 1, hlc = ?1 WHERE id = ?2 AND deleted = 0",
            params![hlc, id],
        )?)?;
        let ids: Vec<String> = {
            let mut stmt =
                tx.prepare("SELECT id FROM messages WHERE conversation_id = ?1 AND deleted = 0")?;
            let rows = stmt.query_map([id], |r| r.get(0))?;
            rows.collect::<std::result::Result<_, _>>()?
        };
        for mid in ids {
            tx.execute(
                "UPDATE messages SET deleted = 1, hlc = ?1 WHERE id = ?2",
                params![hlc, mid],
            )?;
            record_delete(
                &tx,
                "message",
                &mid,
                &hlc,
                &serde_json::json!({ "id": mid }),
            )?;
        }
        record_delete(
            &tx,
            "conversation",
            id,
            &hlc,
            &serde_json::json!({ "id": id }),
        )?;
        tx.commit()?;
        Ok(())
    }
}

/// Merges a remote conversation op.
pub(crate) fn apply_conversation(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute(
            "UPDATE conversations SET deleted = 1, hlc = ?1 WHERE id = ?2",
            params![op.hlc, op.entity_id],
        )?;
        return Ok(());
    }
    let mut conv: Conversation = serde_json::from_str(&op.payload)?;
    if conv.id.is_empty() {
        conv.id = op.entity_id.clone();
    }
    if !conv.book_id.is_empty() {
        remote::stub_book(tx, &conv.book_id, &op.hlc)?;
    }
    let created = if conv.created_at <= 0 {
        now_ms()
    } else {
        conv.created_at
    };
    tx.execute(
        "INSERT INTO conversations (id, book_id, title, hlc, created_at) VALUES (?1, NULLIF(?2, ''), ?3, ?4, ?5) \
         ON CONFLICT(id) DO UPDATE SET title = excluded.title, book_id = excluded.book_id, hlc = excluded.hlc, deleted = 0",
        params![conv.id, conv.book_id, conv.title, op.hlc, created],
    )?;
    Ok(())
}

/// Merges a remote message op.
pub(crate) fn apply_message(tx: &Transaction, op: &RemoteOp) -> Result<()> {
    if op.kind == "delete" {
        tx.execute(
            "UPDATE messages SET deleted = 1, hlc = ?1 WHERE id = ?2",
            params![op.hlc, op.entity_id],
        )?;
        return Ok(());
    }
    let mut msg: Message = serde_json::from_str(&op.payload)?;
    if msg.id.is_empty() {
        msg.id = op.entity_id.clone();
    }
    if msg.conversation_id.is_empty() {
        return Ok(());
    }
    tx.execute(
        "INSERT INTO conversations (id, book_id, title, hlc, created_at) SELECT ?1, NULL, '', ?2, ?3 WHERE NOT EXISTS (SELECT 1 FROM conversations WHERE id = ?1)",
        params![msg.conversation_id, op.hlc, now_ms()],
    )?;
    let created = if msg.created_at <= 0 {
        now_ms()
    } else {
        msg.created_at
    };
    let role = match msg.role.as_str() {
        "user" | "assistant" | "system" => msg.role.as_str(),
        _ => "assistant",
    };
    tx.execute(
        "INSERT INTO messages (id, conversation_id, role, content, citations, hlc, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7) \
         ON CONFLICT(id) DO UPDATE SET role = excluded.role, content = excluded.content, citations = excluded.citations, hlc = excluded.hlc, deleted = 0",
        params![msg.id, msg.conversation_id, role, msg.content, encode_citations(&msg.citations)?, op.hlc, created],
    )?;
    Ok(())
}
