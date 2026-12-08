package di_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/di"
)

type repo interface {
	Name() string
}

type memRepo struct{}

func (m *memRepo) Name() string { return "mem" }

type svc struct {
	r repo
}

func newRepo() repo         { return &memRepo{} }
func newSvc(r repo) *svc    { return &svc{r: r} }

func TestContainerProvideResolveAndInvoke(t *testing.T) {
	c := di.New()
	c.Singleton(newRepo)
	c.Singleton(newSvc)

	var s *svc
	if err := c.Resolve(&s); err != nil {
		t.Fatalf("Resolve failed: %v", err)
	}
	if s == nil || s.r.Name() != "mem" {
		t.Fatalf("unexpected resolved service: %+v", s)
	}

	called := false
	err := c.Invoke(func(resolved *svc) error {
		called = resolved == s
		return nil
	})
	if err != nil || !called {
		t.Fatalf("Invoke failed: err=%v called=%v", err, called)
	}
}

func TestContainerCircularDependency(t *testing.T) {
	type a struct{}
	type b struct{}

	c := di.New()
	c.Singleton(func(x b) a { return a{} })
	c.Singleton(func(y a) b { return b{} })

	var out a
	err := c.Resolve(&out)
	if !errors.Is(err, di.ErrCircularDependency) {
		t.Fatalf("expected ErrCircularDependency, got %v", err)
	}
}

type traceModule struct {
	name   string
	events *[]string
}

func (m *traceModule) Register(c *di.Container) error {
	*m.events = append(*m.events, "reg:"+m.name)
	return nil
}

func (m *traceModule) Boot(ctx context.Context, app *core.App) error {
	*m.events = append(*m.events, "boot:"+m.name)
	return nil
}

func (m *traceModule) Shutdown(ctx context.Context) error {
	*m.events = append(*m.events, "stop:"+m.name)
	return nil
}

func TestRegistryLifecycleOrder(t *testing.T) {
	var events []string
	app := core.New()
	reg := di.NewRegistry(di.New(), app,
		&traceModule{name: "db", events: &events},
		&traceModule{name: "users", events: &events},
	)

	if err := reg.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if err := reg.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}

	want := "reg:db,reg:users,boot:db,boot:users,stop:users,stop:db"
	if strings.Join(events, ",") != want {
		t.Fatalf("got %q, want %q", strings.Join(events, ","), want)
	}
}
