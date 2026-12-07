package platform

import (
	"context"
	"time"

	"ecommerce/config"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/auth/guards/bruteforce"
	authmem "github.com/ishubhamsingh2e/bourbon/framework/auth/mem"
	authsession "github.com/ishubhamsingh2e/bourbon/framework/auth/providers/session"
	authbourbon "github.com/ishubhamsingh2e/bourbon/framework/auth/transport/bourbon"
	"github.com/ishubhamsingh2e/bourbon/framework/cache"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/session"
	"github.com/ishubhamsingh2e/bourbon/framework/session/memstore"
	"github.com/ishubhamsingh2e/bourbon/framework/storage"
)

// Container wires SQLite, memcache, local disk storage, cart sessions, and isolated auth/RBAC.
type Container struct {
	DB           database.DB
	Cache        cache.Cache
	Storage      storage.Storage
	SessionStore session.Store
	AuthManager  *auth.AuthManager
	SessionAuth  *authsession.Provider
	Authorizer   auth.Authorizer
	Hasher       auth.PasswordHasher
	AuthCookie   authbourbon.CookieConfig
}

// NewContainer initializes all ecommerce infrastructure adapters.
func NewContainer(cfg *config.Settings) (*Container, error) {
	db, err := cfg.DBDriver().Open()
	if err != nil {
		return nil, err
	}

	c, err := cfg.CacheDriver().Open()
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	st, err := cfg.StorageDriver().Open()
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	sessStore := memstore.New(5 * time.Minute)
	authSessStore := authmem.NewSessionStore()
	events := authmem.NewEventRecorder()

	sessProv := authsession.New(
		authsession.WithStore(authSessStore),
		authsession.WithTTL(24*time.Hour),
	)
	bfGuard := bruteforce.New(
		bruteforce.WithMaxAttempts(10),
		bruteforce.WithEventPublisher(events),
	)
	authMgr := auth.NewManager(
		auth.WithProvider(sessProv),
		auth.WithGuard(bfGuard),
		auth.WithEventPublisher(events),
	)

	authorizer := auth.NewAuthorizer(
		auth.WithStaticRole(auth.Role{
			Name:        "admin",
			Permissions: []auth.Permission{"catalog:*", "orders:read", "admin:view"},
		}),
		auth.WithStaticRole(auth.Role{
			Name:        "customer",
			Permissions: []auth.Permission{"orders:write", "orders:read"},
		}),
	)

	cookieCfg := authbourbon.DefaultCookieConfig("bourbon_auth")
	cookieCfg.AllowInsecureDev = true

	return &Container{
		DB:           db,
		Cache:        c,
		Storage:      st,
		SessionStore: sessStore,
		AuthManager:  authMgr,
		SessionAuth:  sessProv,
		Authorizer:   authorizer,
		Hasher:       auth.NewPasswordHasher(),
		AuthCookie:   cookieCfg,
	}, nil
}

// Start satisfies core.Lifecycle for application startup.
func (c *Container) Start(_ context.Context) error {
	return nil
}

// Shutdown cleanly closes storage, cache, session store, and SQLite.
func (c *Container) Shutdown(_ context.Context) error {
	if ms, ok := c.SessionStore.(*memstore.MemStore); ok {
		_ = ms.Close()
	}
	if cl, ok := c.Cache.(interface{ Close() error }); ok {
		_ = cl.Close()
	}
	if c.DB != nil {
		return c.DB.Close()
	}
	return nil
}
