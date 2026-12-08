// Package anomaly provides a SessionHistoryStore-backed SecurityGuard detecting
// subnet, country, ASN, and device fingerprint drift.
package anomaly

import (
	"context"

	"github.com/ishubhamsingh2e/bourbon/adapters/stdlib/auth/mem"
	"github.com/ishubhamsingh2e/bourbon/framework/auth"
)

// Option configures Guard.
type Option func(*Guard)

// Guard implements auth.SecurityGuard for client context anomaly detection.
type Guard struct {
	history       auth.SessionHistoryStore
	events        auth.EventPublisher
	rejectOnDrift bool
	clock         auth.Clock
}

// New constructs an anomaly Guard with native in-memory SessionHistoryStore defaults.
func New(opts ...Option) *Guard {
	g := &Guard{
		clock: auth.DefaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(g)
		}
	}
	if g.history == nil {
		g.history = mem.NewSessionHistoryStore()
	}
	return g
}

// WithHistoryStore overrides the SessionHistoryStore (defaults to mem.SessionHistoryStore).
func WithHistoryStore(h auth.SessionHistoryStore) Option {
	return func(g *Guard) { g.history = h }
}

// WithEventPublisher attaches an EventPublisher for anomaly drift alerts.
func WithEventPublisher(pub auth.EventPublisher) Option {
	return func(g *Guard) { g.events = pub }
}

// WithRejectOnDrift causes AfterAuth to return auth.ErrAnomalyDetected when drift is observed.
func WithRejectOnDrift(reject bool) Option {
	return func(g *Guard) { g.rejectOnDrift = reject }
}

// WithClock overrides the clock used when recording clients and emitting events.
func WithClock(clk auth.Clock) Option {
	return func(g *Guard) {
		if clk != nil {
			g.clock = clk
		}
	}
}

func (g *Guard) Name() string { return "anomaly" }

func (g *Guard) BeforeAuth(_ context.Context, _ auth.Credential) error {
	return nil
}

func (g *Guard) AfterAuth(ctx context.Context, cred auth.Credential, p *auth.Principal, authErr error) error {
	if authErr != nil || p == nil || p.ID == "" {
		return nil
	}

	now := g.clock()
	known, err := g.history.GetKnownClients(ctx, p.ID)
	if err != nil {
		return nil
	}

	if len(known) > 0 && isClientDrifted(cred.Client, known) {
		if p.Metadata == nil {
			p.Metadata = make(map[string]any)
		}
		p.Metadata["anomaly_detected"] = true

		if g.events != nil {
			g.events.Publish(ctx, auth.SecurityEvent{
				Type:        "auth.anomaly.drift",
				Severity:    auth.SeverityWarn,
				PrincipalID: p.ID,
				TenantID:    p.TenantID,
				Client:      cred.Client,
				Details:     map[string]any{"known_count": len(known)},
				OccurredAt:  now,
			})
		}
		if g.rejectOnDrift {
			return auth.ErrAnomalyDetected
		}
	}

	_ = g.history.RecordClient(ctx, p.ID, cred.Client, now)
	return nil
}

func isClientDrifted(current auth.ClientContext, known []auth.ClientContext) bool {
	if current.Subnet == "" && current.Fingerprint == "" && current.Country == "" && current.ASN == "" {
		return false
	}
	for _, k := range known {
		subnetMatch := current.Subnet == "" || k.Subnet == "" || current.Subnet == k.Subnet
		fpMatch := current.Fingerprint == "" || k.Fingerprint == "" || current.Fingerprint == k.Fingerprint
		countryMatch := current.Country == "" || k.Country == "" || current.Country == k.Country
		asnMatch := current.ASN == "" || k.ASN == "" || current.ASN == k.ASN
		if subnetMatch && fpMatch && countryMatch && asnMatch {
			return false
		}
	}
	return true
}

var _ auth.SecurityGuard = (*Guard)(nil)
