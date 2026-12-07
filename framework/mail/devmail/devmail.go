// Package devmail provides an in-memory and logger-based implementation of mail.Mailer for development and tests.
package devmail

import (
	"context"
	"log/slog"
	"sync"

	"github.com/ishubhamsingh2e/bourbon/framework/mail"
)

// Mailer records sent emails in memory and logs them.
type Mailer struct {
	mu   sync.RWMutex
	sent []mail.Message
}

// New constructs a DevMail mailer.
func New() *Mailer {
	return &Mailer{
		sent: make([]mail.Message, 0),
	}
}

// Send records the email and logs its delivery.
func (m *Mailer) Send(ctx context.Context, msg mail.Message) error {
	m.mu.Lock()
	m.sent = append(m.sent, msg)
	m.mu.Unlock()

	slog.InfoContext(ctx, "devmail: sent email",
		"from", msg.From,
		"to", msg.To,
		"subject", msg.Subject,
	)
	return nil
}

// SentMessages returns a copy of all emails sent through this mailer.
func (m *Mailer) SentMessages() []mail.Message {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]mail.Message, len(m.sent))
	copy(result, m.sent)
	return result
}

// Reset clears the recorded sent emails.
func (m *Mailer) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = make([]mail.Message, 0)
}
