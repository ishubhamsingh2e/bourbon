package smtp

import (
	"strings"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/mail"
)

func TestSMTPRejectsCRLFHeaderInjection(t *testing.T) {
	m := New(Config{From: "noreply@example.com"})

	cases := []mail.Message{
		{From: "a@b.com\r\nBcc: evil@attacker.com", To: []string{"u@b.com"}, Subject: "ok"},
		{To: []string{"u@b.com\nBcc: evil@attacker.com"}, Subject: "ok"},
		{To: []string{"u@b.com"}, Cc: []string{"c@b.com\rBcc: evil@attacker.com"}, Subject: "ok"},
		{To: []string{"u@b.com"}, Subject: "Hello\r\nBcc: evil@attacker.com"},
		{To: []string{"u@b.com"}, Subject: "ok", Headers: map[string]string{"X-Test": "val\r\nInjected: 1"}},
	}

	for i, msg := range cases {
		if _, err := m.BuildRawMessage(msg); err == nil {
			t.Fatalf("case %d: expected CRLF header injection error, got nil", i)
		}
	}

	raw, err := m.BuildRawMessage(mail.Message{
		To:          []string{"u@b.com"},
		Subject:     "Attachment test",
		Attachments: map[string][]byte{"evil\"\r\n.txt": []byte("hi")},
	})
	if err != nil {
		t.Fatalf("unexpected error for sanitized filename: %v", err)
	}
	if strings.Contains(string(raw), "evil\"\r\n") {
		t.Fatalf("expected sanitized attachment filename in MIME header:\n%s", string(raw))
	}
}
