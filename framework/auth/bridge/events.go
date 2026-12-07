// Package bridge provides optional adapters connecting framework/auth ports to Bourbon subsystems.
package bridge

import (
	"context"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/events"
)

// EventBusPublisher adapts Bourbon's events.Bus to auth.EventPublisher.
type EventBusPublisher struct {
	bus events.Bus
}

// NewEventPublisher creates an auth.EventPublisher forwarding security events to bus.
func NewEventPublisher(bus events.Bus) *EventBusPublisher {
	return &EventBusPublisher{bus: bus}
}

// Publish dispatches event asynchronously onto the configured events.Bus.
func (p *EventBusPublisher) Publish(ctx context.Context, event auth.SecurityEvent) {
	if p == nil || p.bus == nil {
		return
	}
	_ = p.bus.Publish(ctx, events.NewEvent(event.Type, event))
}

var _ auth.EventPublisher = (*EventBusPublisher)(nil)
