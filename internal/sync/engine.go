package sync

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"emberquire/internal/store"
)

type Engine struct {
	store  *store.Store
	api    *Client
	key    *Key // nil = plaintext payloads (still wrapped in an Envelope shape)
	device string
	kick   chan struct{}
	// OnSync, when set, runs on the caller's goroutine after every
	// successful push+pull round so the UI can re-read merged state.
	OnSync func()
}

func NewEngine(s *store.Store, api *Client, key *Key, device string) *Engine {
	return &Engine{store: s, api: api, key: key, device: device, kick: make(chan struct{}, 1)}
}

// Kick asks the loop to sync soon (callers debounce).
func (e *Engine) Kick() {
	select {
	case e.kick <- struct{}{}:
	default:
	}
}

// Run drives the periodic sync loop until ctx is cancelled.
func (e *Engine) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.kick:
		case <-ticker.C:
		}
		if err := e.Sync(ctx); err != nil {
			time.Sleep(backoff(err))
		}
	}
}

func backoff(err error) time.Duration {
	var herr *HTTPError
	if errors.As(err, &herr) && herr.Status < 500 && herr.Status != http.StatusTooManyRequests {
		return time.Hour
	}
	return time.Minute
}

// Sync runs one push + pull round.
func (e *Engine) Sync(ctx context.Context) error {
	for {
		ops, err := e.store.Outbox(ctx, 500)
		if err != nil {
			return err
		}
		if len(ops) == 0 {
			break
		}
		wire, err := e.seal(ops)
		if err != nil {
			return err
		}
		resp, err := e.api.Push(ctx, e.device, wire)
		if err != nil {
			return err
		}
		conflicts := e.openWire(ctx, resp.Conflicts)
		if err := e.store.FinishPush(ctx, ops[len(ops)-1].Seq, resp.Cursor, conflicts); err != nil {
			return err
		}
	}

	for {
		since, err := e.store.Cursor(ctx)
		if err != nil {
			return err
		}
		resp, err := e.api.Pull(ctx, since, 500)
		if err != nil {
			return err
		}
		plain := e.openSeq(ctx, resp.Ops)
		if err := e.store.ApplyRemote(ctx, plain, resp.NextSeq); err != nil {
			return err
		}
		if !resp.HasMore {
			break
		}
	}
	if err := e.store.SetSetting(ctx, "last_sync_at", time.Now().UTC().Format(time.RFC3339)); err != nil {
		return err
	}
	if e.OnSync != nil {
		e.OnSync()
	}
	return nil
}

func (e *Engine) sealPayload(opID string, plain []byte) (Envelope, error) {
	if e.key != nil {
		return e.key.Seal([]byte(opID), plain)
	}
	// Plaintext mode still uses the envelope shape with v=1 and a fixed
	// nonce-less marker so the server schema stays identical; payload is
	// base64-wrapped plaintext, marked by n="".
	return Envelope{V: 1, N: "", C: encodePlain(plain)}, nil
}

func (e *Engine) openPayload(opID string, env Envelope) ([]byte, error) {
	if e.key != nil {
		return e.key.Open(env, []byte(opID))
	}
	return decodePlain(env.C)
}

func (e *Engine) seal(ops []store.OutboxOp) ([]WireOp, error) {
	out := make([]WireOp, 0, len(ops))
	for _, op := range ops {
		env, err := e.sealPayload(op.OpID, op.Payload)
		if err != nil {
			return nil, err
		}
		out = append(out, WireOp{
			OpID: op.OpID, DeviceID: e.device, Entity: op.Entity,
			EntityID: op.EntityID, HLC: op.HLC, Kind: op.Kind, Payload: env,
		})
	}
	return out, nil
}

func (e *Engine) openWire(ctx context.Context, ops []WireOp) []store.RemoteOp {
	out := make([]store.RemoteOp, 0, len(ops))
	for _, w := range ops {
		plain, err := e.openPayload(w.OpID, w.Payload)
		if err != nil {
			e.store.RecordSkip(ctx, w.OpID, w.Entity, w.EntityID, "解密失败："+err.Error())
			continue
		}
		out = append(out, store.RemoteOp{
			OpID: w.OpID, DeviceID: w.DeviceID, Entity: w.Entity,
			EntityID: w.EntityID, HLC: w.HLC, Kind: w.Kind, Payload: json.RawMessage(plain),
		})
	}
	return out
}

func encodePlain(plain []byte) string {
	return base64.StdEncoding.EncodeToString(plain)
}

func decodePlain(c string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(c)
}

func (e *Engine) openSeq(ctx context.Context, ops []SeqWireOp) []store.RemoteOp {
	out := make([]store.RemoteOp, 0, len(ops))
	for _, w := range ops {
		plain, err := e.openPayload(w.OpID, w.Payload)
		if err != nil {
			e.store.RecordSkip(ctx, w.OpID, w.Entity, w.EntityID, "解密失败："+err.Error())
			continue
		}
		out = append(out, store.RemoteOp{
			Seq: w.Seq, OpID: w.OpID, DeviceID: w.DeviceID, Entity: w.Entity,
			EntityID: w.EntityID, HLC: w.HLC, Kind: w.Kind, Payload: json.RawMessage(plain),
		})
	}
	return out
}
