package realtime

import "context"

// PubSub defines a distributed publish/subscribe backplane for synchronizing Hub broadcasts across server nodes.
type PubSub interface {
	Publish(ctx context.Context, channel string, msg Message) error
	Subscribe(ctx context.Context, channel string, onMessage func(Message)) (unsubscribe func(), err error)
	Close() error
}
