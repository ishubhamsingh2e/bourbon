package redis

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/session"
	goredis "github.com/redis/go-redis/v9"
)

type sessionRecord struct {
	Values  map[string]any `json:"values"`
	Flashes map[string]any `json:"flashes"`
}

// SessionStore implements session.Store backed by Redis.
type SessionStore struct {
	client *Client
}

// NewSessionStore returns a Redis-backed session.Store.
func NewSessionStore(client *Client) *SessionStore {
	return &SessionStore{client: client}
}

func (s *SessionStore) sessionKey(id string) string {
	return s.client.key("session", id)
}

// Load retrieves a session from Redis or returns a fresh session if not found.
func (s *SessionStore) Load(ctx context.Context, id string) (*session.Session, error) {
	sess := session.New(id)
	data, err := s.client.raw.Get(ctx, s.sessionKey(id)).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return sess, nil
		}
		return nil, err
	}

	var rec sessionRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, err
	}
	sess.Restore(rec.Values, rec.Flashes)
	return sess, nil
}

// Save persists session values and flash data to Redis with ttl.
func (s *SessionStore) Save(ctx context.Context, sess *session.Session, ttl time.Duration) error {
	if sess == nil {
		return nil
	}
	if sess.IsDestroyed() {
		return s.Destroy(ctx, sess.ID())
	}
	data, err := json.Marshal(sessionRecord{
		Values:  sess.Values(),
		Flashes: sess.Flashes(),
	})
	if err != nil {
		return err
	}
	return s.client.raw.Set(ctx, s.sessionKey(sess.ID()), data, ttl).Err()
}

// Destroy deletes the session record from Redis.
func (s *SessionStore) Destroy(ctx context.Context, id string) error {
	return s.client.raw.Del(ctx, s.sessionKey(id)).Err()
}
