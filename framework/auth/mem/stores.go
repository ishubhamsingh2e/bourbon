// Package mem provides thread-safe, zero-dependency in-memory reference implementations
// for all outbound ports defined in package auth.
package mem

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

type cacheEntry struct {
	val       []byte
	count     int64
	isCounter bool
	expiresAt time.Time
}

// CacheStore is a thread-safe in-memory auth.CacheStore.
type CacheStore struct {
	mu    sync.Mutex
	items map[string]cacheEntry
	clock auth.Clock
}

// NewCacheStore constructs an in-memory CacheStore.
func NewCacheStore(clock ...auth.Clock) *CacheStore {
	clk := auth.DefaultClock
	if len(clock) > 0 && clock[0] != nil {
		clk = clock[0]
	}
	return &CacheStore{
		items: make(map[string]cacheEntry),
		clock: clk,
	}
}

func (s *CacheStore) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.items[key]
	if !ok {
		return nil, auth.ErrNotFound
	}
	if !e.expiresAt.IsZero() && s.clock().After(e.expiresAt) {
		delete(s.items, key)
		return nil, auth.ErrNotFound
	}
	return slices.Clone(e.val), nil
}

const memPruneThreshold = 1024

func (s *CacheStore) GetAndDelete(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.items[key]
	if !ok {
		return nil, auth.ErrNotFound
	}
	delete(s.items, key)
	if !e.expiresAt.IsZero() && s.clock().After(e.expiresAt) {
		return nil, auth.ErrNotFound
	}
	return slices.Clone(e.val), nil
}

// Prune removes expired entries from CacheStore and returns the count deleted.
func (s *CacheStore) Prune() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pruneLocked(s.clock())
}

func (s *CacheStore) pruneLocked(now time.Time) int {
	removed := 0
	for k, e := range s.items {
		if !e.expiresAt.IsZero() && now.After(e.expiresAt) {
			delete(s.items, k)
			removed++
		}
	}
	return removed
}

func (s *CacheStore) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	if len(s.items) >= memPruneThreshold {
		s.pruneLocked(now)
	}
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	s.items[key] = cacheEntry{
		val:       slices.Clone(val),
		expiresAt: exp,
	}
	return nil
}

func (s *CacheStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, key)
	return nil
}

func (s *CacheStore) Increment(_ context.Context, key string, ttl time.Duration) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	e, ok := s.items[key]
	if !ok || (!e.expiresAt.IsZero() && now.After(e.expiresAt)) {
		var exp time.Time
		if ttl > 0 {
			exp = now.Add(ttl)
		}
		s.items[key] = cacheEntry{count: 1, isCounter: true, expiresAt: exp}
		return 1, nil
	}
	e.count++
	s.items[key] = e
	return e.count, nil
}

// SessionStore is a thread-safe in-memory auth.SessionStore.
type SessionStore struct {
	mu       sync.RWMutex
	sessions map[string]auth.SessionRecord
	clock    auth.Clock
}

// NewSessionStore constructs an in-memory SessionStore.
func NewSessionStore(clock ...auth.Clock) *SessionStore {
	clk := auth.DefaultClock
	if len(clock) > 0 && clock[0] != nil {
		clk = clock[0]
	}
	return &SessionStore{
		sessions: make(map[string]auth.SessionRecord),
		clock:    clk,
	}
}

func (s *SessionStore) Create(_ context.Context, rec auth.SessionRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sessions) >= memPruneThreshold {
		now := s.clock()
		for id, existing := range s.sessions {
			if !existing.ExpiresAt.IsZero() && now.After(existing.ExpiresAt) {
				delete(s.sessions, id)
			}
		}
	}
	s.sessions[rec.ID] = cloneSession(rec)
	return nil
}

// Prune removes expired sessions and returns the count deleted.
func (s *SessionStore) Prune() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock()
	removed := 0
	for id, existing := range s.sessions {
		if !existing.ExpiresAt.IsZero() && now.After(existing.ExpiresAt) {
			delete(s.sessions, id)
			removed++
		}
	}
	return removed
}

func (s *SessionStore) Get(_ context.Context, sessionID string) (auth.SessionRecord, error) {
	s.mu.RLock()
	rec, ok := s.sessions[sessionID]
	s.mu.RUnlock()
	if !ok {
		return auth.SessionRecord{}, auth.ErrNotFound
	}
	if !rec.ExpiresAt.IsZero() && s.clock().After(rec.ExpiresAt) {
		_ = s.Revoke(context.Background(), sessionID)
		return auth.SessionRecord{}, auth.ErrTokenExpired
	}
	return cloneSession(rec), nil
}

func (s *SessionStore) Touch(_ context.Context, sessionID string, lastSeen, newExpiry time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.sessions[sessionID]
	if !ok {
		return auth.ErrNotFound
	}
	rec.LastSeenAt = lastSeen
	rec.ExpiresAt = newExpiry
	s.sessions[sessionID] = rec
	return nil
}

func (s *SessionStore) Revoke(_ context.Context, sessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sessionID)
	return nil
}

func (s *SessionStore) RevokeAllForPrincipal(_ context.Context, principalID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, rec := range s.sessions {
		if rec.PrincipalID == principalID {
			delete(s.sessions, id)
		}
	}
	return nil
}

func cloneSession(r auth.SessionRecord) auth.SessionRecord {
	cp := r
	cp.Roles = slices.Clone(r.Roles)
	cp.Permissions = slices.Clone(r.Permissions)
	cp.AMR = slices.Clone(r.AMR)
	if r.Metadata != nil {
		cp.Metadata = maps.Clone(r.Metadata)
	}
	return cp
}

// TokenFamilyStore is a thread-safe in-memory auth.TokenFamilyStore with atomic rotation.
type TokenFamilyStore struct {
	mu     sync.Mutex
	tokens map[string]auth.RefreshTokenRecord
	clock  auth.Clock
}

// NewTokenFamilyStore constructs an in-memory TokenFamilyStore.
func NewTokenFamilyStore(clock ...auth.Clock) *TokenFamilyStore {
	clk := auth.DefaultClock
	if len(clock) > 0 && clock[0] != nil {
		clk = clock[0]
	}
	return &TokenFamilyStore{
		tokens: make(map[string]auth.RefreshTokenRecord),
		clock:  clk,
	}
}

func (s *TokenFamilyStore) Create(_ context.Context, rec auth.RefreshTokenRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.tokens) >= memPruneThreshold {
		s.pruneLocked(s.clock())
	}
	s.tokens[rec.TokenHash] = cloneRefresh(rec)
	return nil
}

// Prune removes expired refresh token records and returns the count deleted.
func (s *TokenFamilyStore) Prune() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pruneLocked(s.clock())
}

func (s *TokenFamilyStore) pruneLocked(now time.Time) int {
	removed := 0
	for h, rec := range s.tokens {
		if !rec.ExpiresAt.IsZero() && now.After(rec.ExpiresAt) {
			delete(s.tokens, h)
			removed++
		}
	}
	return removed
}

func (s *TokenFamilyStore) Rotate(_ context.Context, oldHash string, next auth.RefreshTokenRecord) (auth.RotationStatus, auth.RefreshTokenRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.tokens[oldHash]
	if !ok {
		return auth.RotationTokenNotFound, auth.RefreshTokenRecord{}, nil
	}
	if rec.Revoked || rec.Used {
		return auth.RotationTokenReused, cloneRefresh(rec), nil
	}
	if !rec.ExpiresAt.IsZero() && s.clock().After(rec.ExpiresAt) {
		return auth.RotationTokenExpired, cloneRefresh(rec), nil
	}

	rec.Used = true
	s.tokens[oldHash] = rec
	if next.FamilyID == "" {
		next.FamilyID = rec.FamilyID
		next.PrincipalID = rec.PrincipalID
		next.TenantID = rec.TenantID
		next.Roles = slices.Clone(rec.Roles)
		next.Permissions = slices.Clone(rec.Permissions)
		next.AMR = slices.Clone(rec.AMR)
		next.Metadata = maps.Clone(rec.Metadata)
	}
	s.tokens[next.TokenHash] = cloneRefresh(next)
	return auth.RotationSuccess, cloneRefresh(rec), nil
}

func (s *TokenFamilyStore) RevokeFamily(_ context.Context, familyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, rec := range s.tokens {
		if rec.FamilyID == familyID {
			rec.Revoked = true
			s.tokens[h] = rec
		}
	}
	return nil
}

func (s *TokenFamilyStore) RevokeAllForPrincipal(_ context.Context, principalID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for h, rec := range s.tokens {
		if rec.PrincipalID == principalID {
			rec.Revoked = true
			s.tokens[h] = rec
		}
	}
	return nil
}

func cloneRefresh(r auth.RefreshTokenRecord) auth.RefreshTokenRecord {
	cp := r
	cp.Roles = slices.Clone(r.Roles)
	cp.Permissions = slices.Clone(r.Permissions)
	cp.AMR = slices.Clone(r.AMR)
	if r.Metadata != nil {
		cp.Metadata = maps.Clone(r.Metadata)
	}
	return cp
}

// APIKeyStore is a thread-safe in-memory auth.APIKeyStore.
type APIKeyStore struct {
	mu      sync.RWMutex
	byPref  map[string]auth.APIKeyRecord
	byID    map[string]string
}

// NewAPIKeyStore constructs an in-memory APIKeyStore.
func NewAPIKeyStore() *APIKeyStore {
	return &APIKeyStore{
		byPref: make(map[string]auth.APIKeyRecord),
		byID:   make(map[string]string),
	}
}

// Save stores or updates an APIKeyRecord in memory.
func (s *APIKeyStore) Save(rec auth.APIKeyRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byPref[rec.Prefix] = cloneAPIKey(rec)
	if rec.ID != "" {
		s.byID[rec.ID] = rec.Prefix
	}
}

func (s *APIKeyStore) GetByPrefix(_ context.Context, prefix string) (auth.APIKeyRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.byPref[prefix]
	if !ok {
		return auth.APIKeyRecord{}, auth.ErrNotFound
	}
	return cloneAPIKey(rec), nil
}

func (s *APIKeyStore) TouchLastUsed(_ context.Context, id string, usedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	pref, ok := s.byID[id]
	if !ok {
		return nil
	}
	if rec, exists := s.byPref[pref]; exists {
		rec.LastUsedAt = usedAt
		s.byPref[pref] = rec
	}
	return nil
}

func cloneAPIKey(r auth.APIKeyRecord) auth.APIKeyRecord {
	cp := r
	cp.Roles = slices.Clone(r.Roles)
	cp.Permissions = slices.Clone(r.Permissions)
	if r.Metadata != nil {
		cp.Metadata = maps.Clone(r.Metadata)
	}
	return cp
}

// RoleRepository is a thread-safe in-memory auth.RoleRepository.
type RoleRepository struct {
	mu    sync.RWMutex
	roles map[string]auth.Role // key: tenantID + "\x00" + name
}

// NewRoleRepository constructs an in-memory RoleRepository.
func NewRoleRepository() *RoleRepository {
	return &RoleRepository{
		roles: make(map[string]auth.Role),
	}
}

// Save registers or replaces a Role definition.
func (s *RoleRepository) Save(role auth.Role) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := role
	cp.Permissions = slices.Clone(role.Permissions)
	s.roles[role.TenantID+"\x00"+role.Name] = cp
}

func (s *RoleRepository) GetRoles(_ context.Context, tenantID string, names []string) ([]auth.Role, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var out []auth.Role
	for _, name := range names {
		if r, ok := s.roles[tenantID+"\x00"+name]; ok {
			cp := r
			cp.Permissions = slices.Clone(r.Permissions)
			out = append(out, cp)
			continue
		}
		if tenantID != "" {
			if r, ok := s.roles["\x00"+name]; ok {
				cp := r
				cp.Permissions = slices.Clone(r.Permissions)
				out = append(out, cp)
			}
		}
	}
	return out, nil
}

// SessionHistoryStore is a thread-safe in-memory auth.SessionHistoryStore.
type SessionHistoryStore struct {
	mu      sync.RWMutex
	clients map[string][]auth.ClientContext
}

// NewSessionHistoryStore constructs an in-memory SessionHistoryStore.
func NewSessionHistoryStore() *SessionHistoryStore {
	return &SessionHistoryStore{
		clients: make(map[string][]auth.ClientContext),
	}
}

func (s *SessionHistoryStore) GetKnownClients(_ context.Context, principalID string) ([]auth.ClientContext, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.clients[principalID]), nil
}

func (s *SessionHistoryStore) RecordClient(_ context.Context, principalID string, client auth.ClientContext, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.clients[principalID]
	for _, existing := range list {
		if existing.Subnet == client.Subnet && existing.Fingerprint == client.Fingerprint && existing.Country == client.Country {
			return nil
		}
	}
	s.clients[principalID] = append(list, client)
	return nil
}

// EventRecorder is a thread-safe in-memory auth.EventPublisher for testing and diagnostics.
type EventRecorder struct {
	mu     sync.Mutex
	events []auth.SecurityEvent
}

// NewEventRecorder constructs an in-memory EventRecorder.
func NewEventRecorder() *EventRecorder {
	return &EventRecorder{}
}

func (r *EventRecorder) Publish(_ context.Context, event auth.SecurityEvent) {
	r.mu.Lock()
	r.events = append(r.events, event)
	r.mu.Unlock()
}

// Events returns a snapshot of recorded security events.
func (r *EventRecorder) Events() []auth.SecurityEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

var (
	_ auth.CacheStore          = (*CacheStore)(nil)
	_ auth.AtomicCacheStore    = (*CacheStore)(nil)
	_ auth.SessionStore        = (*SessionStore)(nil)
	_ auth.TokenFamilyStore    = (*TokenFamilyStore)(nil)
	_ auth.APIKeyStore         = (*APIKeyStore)(nil)
	_ auth.RoleRepository      = (*RoleRepository)(nil)
	_ auth.SessionHistoryStore = (*SessionHistoryStore)(nil)
	_ auth.EventPublisher      = (*EventRecorder)(nil)
)
