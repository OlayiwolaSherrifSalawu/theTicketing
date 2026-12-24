// Package email sends the site's email. It is the only code that talks to
// the email provider.
package email

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	brevoURL   = "https://api.brevo.com/v3/smtp/email"
	senderName = "theTicketing"
)

// Brevo sends through Brevo's HTTP API. Hosts such as Render's free plan
// block the SMTP ports, and HTTPS always gets out.
type Brevo struct {
	key, from, url string
	client         *http.Client
}

// NewBrevo returns a sender that uses this API key. from must be a sender
// verified in the Brevo account.
func NewBrevo(key, from string) *Brevo {
	return &Brevo{key, from, brevoURL, &http.Client{Timeout: 15 * time.Second}}
}

type address struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email"`
}

// Send sends a plain-text email to one person.
func (b *Brevo) Send(ctx context.Context, to, subject, text string) error {
	body, err := json.Marshal(struct {
		Sender  address   `json:"sender"`
		To      []address `json:"to"`
		Subject string    `json:"subject"`
		Text    string    `json:"textContent"`
	}{address{senderName, b.from}, []address{{Email: to}}, subject, text})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("api-key", b.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 == 2 {
		return nil
	}
	// Brevo says what is wrong, such as a bad key or an unverified sender.
	// Addresses of members stay out of the logs.
	reason, _ := io.ReadAll(io.LimitReader(resp.Body, 500))
	return fmt.Errorf("brevo: %s: %s", resp.Status, strings.ReplaceAll(string(reason), to, "(recipient)"))
}
