// Package resend provides a transactional email adapter for Resend using net/http.
package resend

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/mail"
)

const defaultBaseURL = "https://api.resend.com"

// Config configures the Resend HTTP mailer.
type Config struct {
	APIKey      string
	BaseURL     string
	DefaultFrom string
	HTTPClient  *http.Client
}

// Mailer implements mail.Mailer using the Resend REST API.
type Mailer struct {
	apiKey      string
	baseURL     string
	defaultFrom string
	client      *http.Client
}

// New creates a Resend Mailer from cfg.
func New(cfg Config) (*Mailer, error) {
	if cfg.APIKey == "" {
		return nil, errors.New("resend: api key is required")
	}
	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &Mailer{
		apiKey:      cfg.APIKey,
		baseURL:     baseURL,
		defaultFrom: cfg.DefaultFrom,
		client:      client,
	}, nil
}

type attachmentPayload struct {
	Filename string `json:"filename"`
	Content  string `json:"content"`
}

type emailPayload struct {
	From        string              `json:"from"`
	To          []string            `json:"to"`
	Cc          []string            `json:"cc,omitempty"`
	Bcc         []string            `json:"bcc,omitempty"`
	Subject     string              `json:"subject"`
	Text        string              `json:"text,omitempty"`
	HTML        string              `json:"html,omitempty"`
	Headers     map[string]string   `json:"headers,omitempty"`
	Attachments []attachmentPayload `json:"attachments,omitempty"`
}

// Send delivers msg via the Resend /emails API.
func (m *Mailer) Send(ctx context.Context, msg mail.Message) error {
	from := msg.From
	if from == "" {
		from = m.defaultFrom
	}
	if from == "" {
		return errors.New("resend: sender address is required")
	}
	if len(msg.To) == 0 {
		return errors.New("resend: at least one recipient is required")
	}

	payload := emailPayload{
		From:    from,
		To:      msg.To,
		Cc:      msg.Cc,
		Bcc:     msg.Bcc,
		Subject: msg.Subject,
		Text:    msg.TextBody,
		HTML:    msg.HTMLBody,
		Headers: msg.Headers,
	}
	for name, content := range msg.Attachments {
		payload.Attachments = append(payload.Attachments, attachmentPayload{
			Filename: name,
			Content:  base64.StdEncoding.EncodeToString(content),
		})
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.baseURL+"/emails", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+m.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("resend: api returned %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	return nil
}
