package stdlib_test

import (
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/mem"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/providers/jwt"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/cache/memcache"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	eventinprocess "github.com/ishubhamsingh2e/bourbon/adapters/stdlib/events/inprocess"
	jobinprocess "github.com/ishubhamsingh2e/bourbon/adapters/stdlib/jobs/inprocess"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/mail/devmail"
	realtimeinprocess "github.com/ishubhamsingh2e/bourbon/adapters/stdlib/realtime/inprocess"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/session/memstore"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/storage/localfs"
	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/template"
	"github.com/ishubhamsingh2e/bourbon/framework/testing/contracts"
	"github.com/ishubhamsingh2e/bourbon/framework/validation"
)

func TestMemCacheContractCompliance(t *testing.T) {
	c := memcache.New(0)
	defer c.Close()
	contracts.VerifyCacheContract(t, c)
}

func TestMemStoreContractCompliance(t *testing.T) {
	s := memstore.New(0)
	defer s.Close()
	contracts.VerifySessionStoreContract(t, s)
}

func TestJWTProviderContractCompliance(t *testing.T) {
	provider := jwt.NewHMAC([]byte("contract_signing_key_456_0123456789"))
	contracts.VerifyAccessTokenIssuerContract(t, provider, provider)

	tok, _ := provider.IssueAccessToken(t.Context(), auth.Principal{ID: "contract_user", Roles: []string{"user"}}, time.Hour)
	contracts.VerifyAuthProviderContract(
		t,
		provider,
		"bearer",
		auth.Credential{Scheme: "bearer", Raw: tok},
		auth.Credential{Scheme: "bearer", Raw: "invalid.token.format"},
	)
}

func TestTokenManagerContractCompliance(t *testing.T) {
	provider := jwt.NewHMAC([]byte("contract_signing_key_456_0123456789"))
	tm := auth.NewTokenManager(mem.NewTokenFamilyStore(), provider)
	contracts.VerifyTokenManagerContract(t, tm)
}

func TestStdHTTPDriverContractCompliance(t *testing.T) {
	contracts.VerifyHTTPDriverContract(t, core.StdHTTPDriver{})
}

func TestSchemaValidatorContractCompliance(t *testing.T) {
	validator := validation.New().
		Field("email", validation.Required(), validation.Email()).
		Field("age", validation.Required(), validation.Min(18))

	validMap := map[string]any{"email": "test@example.com", "age": 21}
	invalidMap := map[string]any{"email": "bad-email", "age": 12}

	contracts.VerifyValidatorContract(t, validator, validMap, invalidMap)
}

func TestTemplateEngineContractCompliance(t *testing.T) {
	mockFS := fstest.MapFS{
		"welcome.html": &fstest.MapFile{
			Data: []byte(`<h1>Welcome {{.User}}</h1>`),
		},
	}
	engine := template.New(mockFS, "*.html", false)
	contracts.VerifyViewRendererContract(t, engine, "welcome.html", map[string]any{"User": "Gopher"}, "<h1>Welcome Gopher</h1>")
}

func TestInProcessBusContractCompliance(t *testing.T) {
	bus := eventinprocess.New(50)
	defer bus.Close()
	contracts.VerifyEventBusContract(t, bus)
}

func TestInProcessQueueContractCompliance(t *testing.T) {
	q := jobinprocess.New()
	contracts.VerifyJobQueueContract(t, q)
}

func TestInProcessHubContractCompliance(t *testing.T) {
	hub := realtimeinprocess.New()
	contracts.VerifyRealtimeHubContract(t, hub)
}

func TestLocalFSContractCompliance(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "contract_storage_*")
	if err != nil {
		t.Fatalf("failed creating temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	store, err := localfs.New(tempDir)
	if err != nil {
		t.Fatalf("localfs.New failed: %v", err)
	}
	contracts.VerifyStorageContract(t, store)
}

func TestDevMailContractCompliance(t *testing.T) {
	mailer := devmail.New()
	contracts.VerifyMailerContract(t, mailer)
}
