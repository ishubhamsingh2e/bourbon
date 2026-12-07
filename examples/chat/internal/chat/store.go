package chat

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

var (
	// ErrRoomNotFound is returned when the requested room code does not exist.
	ErrRoomNotFound = errors.New("chat: room not found")
	// ErrInvalidPassword is returned when the supplied password fails verification.
	ErrInvalidPassword = errors.New("chat: incorrect room password")
)

// Message represents a single realtime chat message inside a room.
type Message struct {
	ID        string    `json:"id"`
	RoomCode  string    `json:"room_code"`
	Sender    string    `json:"sender"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type room struct {
	code         string
	passwordHash string
	createdAt    time.Time
	messages     []Message
}

// Store maintains active password-protected chat rooms and bounded message histories.
type Store struct {
	mu     sync.RWMutex
	rooms  map[string]*room
	hasher auth.PasswordHasher
}

// NewStore initializes a thread-safe in-memory room store.
func NewStore() *Store {
	return &Store{
		rooms:  make(map[string]*room),
		hasher: auth.NewPasswordHasher(),
	}
}

// CreateRoom allocates a unique random room code protected by a salted password hash.
func (s *Store) CreateRoom(password string) (string, error) {
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	code := randomCode(6)
	for _, exists := s.rooms[code]; exists; _, exists = s.rooms[code] {
		code = randomCode(6)
	}

	s.rooms[code] = &room{
		code:         code,
		passwordHash: hash,
		createdAt:    time.Now().UTC(),
		messages:     make([]Message, 0, 32),
	}
	return code, nil
}

// Join verifies room existence and constant-time password match, returning recent messages.
func (s *Store) Join(code, password string) ([]Message, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))

	s.mu.RLock()
	r, exists := s.rooms[normalized]
	if !exists {
		s.mu.RUnlock()
		return nil, ErrRoomNotFound
	}
	hash := r.passwordHash
	msgs := append([]Message(nil), r.messages...)
	s.mu.RUnlock()

	ok, err := s.hasher.Verify(password, hash)
	if err != nil || !ok {
		return nil, ErrInvalidPassword
	}
	return msgs, nil
}

// AppendMessage records a message inside a room and returns the saved Message.
func (s *Store) AppendMessage(code, sender, body string) (Message, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))

	s.mu.Lock()
	defer s.mu.Unlock()

	r, exists := s.rooms[normalized]
	if !exists {
		return Message{}, ErrRoomNotFound
	}

	msg := Message{
		ID:        randomHex(8),
		RoomCode:  normalized,
		Sender:    sender,
		Body:      body,
		CreatedAt: time.Now().UTC(),
	}
	r.messages = append(r.messages, msg)
	if len(r.messages) > 200 {
		r.messages = r.messages[len(r.messages)-200:]
	}
	return msg, nil
}

// Messages returns a snapshot of recent messages in code.
func (s *Store) Messages(code string) ([]Message, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))

	s.mu.RLock()
	defer s.mu.RUnlock()

	r, exists := s.rooms[normalized]
	if !exists {
		return nil, ErrRoomNotFound
	}
	return append([]Message(nil), r.messages...), nil
}

const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomCode(length int) string {
	raw := make([]byte, length)
	_, _ = rand.Read(raw)
	out := make([]byte, length)
	for i := range raw {
		out[i] = codeAlphabet[int(raw[i])%len(codeAlphabet)]
	}
	return string(out)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
