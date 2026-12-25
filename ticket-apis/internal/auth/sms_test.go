package auth

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const (
	testPhone = "+9779812345678"
	testToken = "fake-token-for-tests"
	testText  = "Your ticket booking code is 123456. It expires in 5 minutes."
)

// fakeAakash answers like the real server. No test ever talks to the real one.
func fakeAakash(t *testing.T, h http.HandlerFunc) *AakashSender {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewAakashSender(srv.URL, testToken)
}

func answer(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) }
}

func TestAakashSuccess(t *testing.T) {
	calls := 0
	a := fakeAakash(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("%s ?%s %s", r.Method, r.URL.RawQuery, r.Header.Get("Content-Type"))
		}
		if r.PostFormValue("auth_token") != testToken || r.PostFormValue("to") != "9812345678" || r.PostFormValue("text") != testText {
			t.Errorf("form = %v", r.PostForm)
		}
		answer(`{"error":false,"message":"1 messages has been queued for delivery","data":{"valid":[{"id":1,"mobile":"9812345678","text":"x","credit":1}],"invalid":[]}}`)(w, r)
	})
	if err := a.Send(t.Context(), testPhone, testText); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("%d calls", calls)
	}
}

func TestAakashFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		body, want string
	}{
		"bad token":         {`{"error":true,"message":"Invalid token ` + testToken + ` for 9812345678","data":[]}`, "Invalid token [token] for [number]"},
		"no balance":        {`{"error":true,"message":"Not enough balance.","data":[]}`, "not enough balance"},
		"number in invalid": {`{"error":false,"message":"","data":{"valid":[],"invalid":[{"mobile":"9812345678"}]}}`, "did not list the number"},
		"not JSON":          {`<html>oops</html>`, "not the expected JSON"},
		"no error field":    {`{}`, "not the expected JSON"},
	} {
		err := fakeAakash(t, answer(tc.body)).Send(t.Context(), testPhone, testText)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for _, secret := range []string{testToken, "9812345678", "123456"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error leaks %q: %v", name, secret, err)
			}
		}
		if errors.Is(err, ErrNoBalance) != (name == "no balance") {
			t.Errorf("%s: ErrNoBalance = %v", name, errors.Is(err, ErrNoBalance))
		}
	}
}

func TestAakashTimeoutIsNotRetried(t *testing.T) {
	calls := make(chan struct{}, 10)
	release := make(chan struct{})
	a := fakeAakash(t, func(http.ResponseWriter, *http.Request) { calls <- struct{}{}; <-release })
	defer close(release)
	if a.client.Timeout != 5*time.Second {
		t.Fatalf("timeout = %v, want 5s", a.client.Timeout)
	}
	a.client.Timeout = 100 * time.Millisecond
	err := a.Send(t.Context(), testPhone, testText)
	if err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("err = %v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("%d calls, want 1", len(calls))
	}
}

func TestForeignNumberIsNeverSent(t *testing.T) {
	a := fakeAakash(t, func(http.ResponseWriter, *http.Request) { t.Error("sent") })
	if err := a.Send(t.Context(), "+919812345678", testText); !errors.Is(err, ErrBadPhone) {
		t.Fatal(err)
	}
}

func TestCheckPhone(t *testing.T) {
	for phone, ok := range map[string]bool{
		"+9779612345678": true, "+9779712345678": true, "+9779812345678": true,
		"9812345678": false, "+9779512345678": false, "+977981234567": false, "+97798123456789": false,
		"+919812345678": false, "": false, "+9779812345678\n": false, "+977 9812345678": false, "+977981234567८": false,
	} {
		if (CheckPhone(phone) == nil) != ok {
			t.Errorf("%q: ok = %v, want %v", phone, !ok, ok)
		}
	}
}

func TestConsoleSenderMasksTheNumber(t *testing.T) {
	var buf bytes.Buffer
	ConsoleSender{slog.New(slog.NewTextHandler(&buf, nil))}.Send(t.Context(), testPhone, testText)
	if strings.Contains(buf.String(), "9812345678") || !strings.Contains(buf.String(), "123456") {
		t.Fatal(buf.String())
	}
}

func TestCodeMessageFitsOneSMS(t *testing.T) {
	if m := CodeMessage("123456"); m != testText || len(m) >= 160 {
		t.Fatalf("%d: %s", len(m), m)
	}
}
