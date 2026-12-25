package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const smsTimeout = 5 * time.Second

// ErrNoBalance means nobody can log in until the SMS account is topped up.
var ErrNoBalance = errors.New("the SMS account has not enough balance")

// SMSSender sends one text message. A nil error means the provider accepted
// it, not that it arrived.
type SMSSender interface {
	Send(ctx context.Context, phone, text string) error
}

// ConsoleSender prints messages to the log instead of sending them. It must
// never run in production, because the text holds a login code.
type ConsoleSender struct{ Log *slog.Logger }

func (c ConsoleSender) Send(_ context.Context, phone, text string) error {
	c.Log.Info("SMS not sent, printed instead", "to", MaskPhone(phone), "text", text)
	return nil
}

// AakashSender sends through Aakash SMS, API v3.
type AakashSender struct {
	url, token string
	client     *http.Client
}

func NewAakashSender(url, token string) *AakashSender {
	return &AakashSender{url: url, token: token, client: &http.Client{
		Timeout: smsTimeout,
		// A redirect would post the token to an address we did not choose.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Send never retries: a second try could send, and charge, twice.
func (a *AakashSender) Send(ctx context.Context, phone, text string) error {
	to, err := localNumber(phone)
	if err != nil {
		return err
	}
	form := url.Values{"auth_token": {a.token}, "to": {to}, "text": {text}}
	// Always POST. With GET the token would end up in URLs and logs.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("aakash: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return fmt.Errorf("aakash: %w", err)
	}

	// On an error, data is an empty list instead of an object. So read error
	// first and decode data only after it.
	var answer struct {
		Error   *bool           `json:"error"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &answer); err != nil || answer.Error == nil {
		return fmt.Errorf("aakash: status %d with an answer that is not the expected JSON", res.StatusCode)
	}
	if *answer.Error {
		if strings.Contains(strings.ToLower(answer.Message), "not enough balance") {
			return ErrNoBalance
		}
		// The provider's words may repeat what we sent.
		safe := strings.NewReplacer(a.token, "[token]", to, "[number]", text, "[text]").Replace(answer.Message)
		return fmt.Errorf("aakash refused: %s", safe)
	}
	var data struct {
		Valid []json.RawMessage `json:"valid"`
	}
	if err := json.Unmarshal(answer.Data, &data); err != nil {
		return errors.New("aakash: the data in the answer is not the expected JSON")
	}
	for _, v := range data.Valid {
		if bytes.Contains(v, []byte(to)) {
			return nil
		}
	}
	return errors.New("aakash did not list the number as valid")
}
