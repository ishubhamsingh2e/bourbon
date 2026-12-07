package auth

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
)

// Permission follows a hierarchical "resource:action" format supporting "*" wildcards.
type Permission string

// Implies reports whether the granted permission pattern satisfies target.
// Supports "*" full wildcard and ":*" namespace wildcards (e.g. "users:*" implies "users:read").
func (p Permission) Implies(target Permission) bool {
	pat := string(p)
	tgt := string(target)
	if pat == "*" || (pat != "" && pat == tgt) {
		return true
	}
	if strings.HasSuffix(pat, ":*") {
		prefix := strings.TrimSuffix(pat, ":*")
		if tgt == prefix || strings.HasPrefix(tgt, prefix+":") {
			return true
		}
	}
	return false
}

// PermissionMatcher evaluates whether a granted permission satisfies a required permission.
type PermissionMatcher func(granted, required Permission) bool

// DefaultPermissionMatcher delegates to Permission.Implies.
func DefaultPermissionMatcher(granted, required Permission) bool {
	return granted.Implies(required)
}

// Role groups permissions under a named identifier (static in code or dynamic in DB).
type Role struct {
	Name        string
	TenantID    string // Empty for global/system roles
	Permissions []Permission
}

// Authorizer evaluates RBAC and direct permission policies.
type Authorizer interface {
	Can(ctx context.Context, p Principal, required Permission) (bool, error)
	CanAll(ctx context.Context, p Principal, required ...Permission) (bool, error)
	CanAny(ctx context.Context, p Principal, required ...Permission) (bool, error)
}

// AuthorizerOption configures RBACAuthorizer.
type AuthorizerOption func(*RBACAuthorizer)

// RBACAuthorizer evaluates direct permissions, static roles, and dynamic RoleRepository roles.
type RBACAuthorizer struct {
	mu      sync.RWMutex
	static  map[string]Role // key: tenantID + "\x00" + name
	repo    RoleRepository
	matcher PermissionMatcher
}

// NewAuthorizer constructs an RBACAuthorizer with optional static roles, dynamic repository, or matcher overrides.
func NewAuthorizer(opts ...AuthorizerOption) *RBACAuthorizer {
	a := &RBACAuthorizer{
		static:  make(map[string]Role),
		matcher: DefaultPermissionMatcher,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(a)
		}
	}
	return a
}

// WithStaticRole registers a single static role definition.
func WithStaticRole(role Role) AuthorizerOption {
	return func(a *RBACAuthorizer) {
		if role.Name == "" {
			return
		}
		cp := role
		cp.Permissions = slices.Clone(role.Permissions)
		a.static[role.TenantID+"\x00"+role.Name] = cp
	}
}

// WithStaticRoles registers a slice of static role definitions.
func WithStaticRoles(roles ...Role) AuthorizerOption {
	return func(a *RBACAuthorizer) {
		for _, r := range roles {
			WithStaticRole(r)(a)
		}
	}
}

// WithRoleRepository attaches a dynamic RoleRepository for tenant-scoped or runtime roles.
func WithRoleRepository(repo RoleRepository) AuthorizerOption {
	return func(a *RBACAuthorizer) {
		a.repo = repo
	}
}

// WithPermissionMatcher overrides the permission matching function.
func WithPermissionMatcher(fn PermissionMatcher) AuthorizerOption {
	return func(a *RBACAuthorizer) {
		if fn != nil {
			a.matcher = fn
		}
	}
}

// DefineRole registers or updates a static role at runtime.
func (a *RBACAuthorizer) DefineRole(role Role) {
	if role.Name == "" {
		return
	}
	cp := role
	cp.Permissions = slices.Clone(role.Permissions)
	a.mu.Lock()
	a.static[role.TenantID+"\x00"+role.Name] = cp
	a.mu.Unlock()
}

// Can checks whether p holds required permission directly or via resolved roles.
// Dynamic tenant-scoped roles override static roles of the same name.
func (a *RBACAuthorizer) Can(ctx context.Context, p Principal, required Permission) (bool, error) {
	for _, perm := range p.Permissions {
		if a.matcher(perm, required) {
			return true, nil
		}
	}

	if len(p.Roles) == 0 {
		return false, nil
	}

	dynamicByName := make(map[string]Role)
	if a.repo != nil {
		dynRoles, err := a.repo.GetRoles(ctx, p.TenantID, p.Roles)
		if err != nil {
			return false, err
		}
		for _, r := range dynRoles {
			dynamicByName[r.Name] = r
		}
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	for _, roleName := range p.Roles {
		if dyn, ok := dynamicByName[roleName]; ok {
			// Tenant-scoped dynamic role overrides static role of the same name.
			if dyn.TenantID != "" && dyn.TenantID == p.TenantID {
				if a.roleImplies(dyn, required) {
					return true, nil
				}
				continue
			}
		}

		// Tenant-specific static role, then global static role, then non-tenant dynamic fallback.
		if p.TenantID != "" {
			if st, ok := a.static[p.TenantID+"\x00"+roleName]; ok {
				if a.roleImplies(st, required) {
					return true, nil
				}
				continue
			}
		}
		if st, ok := a.static["\x00"+roleName]; ok {
			if a.roleImplies(st, required) {
				return true, nil
			}
			continue
		}
		if dyn, ok := dynamicByName[roleName]; ok {
			if a.roleImplies(dyn, required) {
				return true, nil
			}
		}
	}

	return false, nil
}

func (a *RBACAuthorizer) roleImplies(r Role, required Permission) bool {
	for _, perm := range r.Permissions {
		if a.matcher(perm, required) {
			return true
		}
	}
	return false
}

// CanAll verifies that p satisfies all required permissions.
func (a *RBACAuthorizer) CanAll(ctx context.Context, p Principal, required ...Permission) (bool, error) {
	for _, req := range required {
		ok, err := a.Can(ctx, p, req)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// CanAny verifies that p satisfies at least one of the required permissions.
func (a *RBACAuthorizer) CanAny(ctx context.Context, p Principal, required ...Permission) (bool, error) {
	for _, req := range required {
		ok, err := a.Can(ctx, p, req)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// CachedRoleRepository wraps a RoleRepository with a TTL CacheStore per (tenantID, roleName).
type CachedRoleRepository struct {
	inner  RoleRepository
	cache  CacheStore
	ttl    time.Duration
	prefix string
}

// NewCachedRoleRepository wraps inner with TTL caching in cache.
func NewCachedRoleRepository(inner RoleRepository, cache CacheStore, ttl time.Duration) *CachedRoleRepository {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &CachedRoleRepository{
		inner:  inner,
		cache:  cache,
		ttl:    ttl,
		prefix: "auth:role:",
	}
}

func (c *CachedRoleRepository) cacheKey(tenantID, name string) string {
	return c.prefix + tenantID + ":" + name
}

// GetRoles returns roles from cache where present, loading misses from inner.
func (c *CachedRoleRepository) GetRoles(ctx context.Context, tenantID string, names []string) ([]Role, error) {
	if c.inner == nil {
		return nil, nil
	}
	if c.cache == nil {
		return c.inner.GetRoles(ctx, tenantID, names)
	}

	var result []Role
	var misses []string

	for _, name := range names {
		raw, err := c.cache.Get(ctx, c.cacheKey(tenantID, name))
		if err == nil && len(raw) > 0 {
			var r Role
			if jsonErr := json.Unmarshal(raw, &r); jsonErr == nil {
				result = append(result, r)
				continue
			}
		}
		misses = append(misses, name)
	}

	if len(misses) > 0 {
		loaded, err := c.inner.GetRoles(ctx, tenantID, misses)
		if err != nil {
			return nil, err
		}
		for _, r := range loaded {
			result = append(result, r)
			if raw, err := json.Marshal(r); err == nil {
				_ = c.cache.Set(ctx, c.cacheKey(tenantID, r.Name), raw, c.ttl)
			}
		}
	}

	return result, nil
}

// Invalidate evicts cached role entries for tenantID and names.
func (c *CachedRoleRepository) Invalidate(ctx context.Context, tenantID string, names ...string) error {
	if c.cache == nil {
		return nil
	}
	for _, name := range names {
		if err := c.cache.Delete(ctx, c.cacheKey(tenantID, name)); err != nil {
			return err
		}
	}
	return nil
}

var (
	_ Authorizer     = (*RBACAuthorizer)(nil)
	_ RoleRepository = (*CachedRoleRepository)(nil)
)
