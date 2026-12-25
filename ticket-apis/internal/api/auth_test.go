package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"

	"github.com/hexember/ticket-booking/ticket-apis/internal/auth"
	"github.com/hexember/ticket-booking/ticket-apis/internal/testutil"
)

const testPhone = "+9779812345678"

// call sends a request the way our own page would.
func call(h http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Origin", testOrigin)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func withInbox(t *testing.T, change func(*Deps)) (*Server, *testutil.Inbox) {
	d := testDeps(t)
	inbox := &testutil.Inbox{}
	d.Auth = auth.New(d.Pool, d.Redis, d.RedisPrefix, "a-key-only-for-tests-0123456789ab", inbox)
	if change != nil {
		change(&d)
	}
	return New(d), inbox
}

func login(t *testing.T, s *Server, inbox *testutil.Inbox, phone string) *http.Cookie {
	t.Helper()
	if w := call(s, "POST", "/api/v1/auth/otp/send", `{"phone":"`+phone+`"}`, nil); w.Code != 202 {
		t.Fatalf("send: %d %s", w.Code, w.Body)
	}
	w := call(s, "POST", "/api/v1/auth/otp/verify", `{"phone":"`+phone+`","code":"`+inbox.LastCode(t)+`"}`, nil)
	if w.Code != 200 {
		t.Fatalf("verify: %d %s", w.Code, w.Body)
	}
	return w.Result().Cookies()[0]
}

func TestLoginMeLogout(t *testing.T) {
	s, inbox := withInbox(t, nil)
	if w := call(s, "GET", "/api/v1/auth/me", "", nil); w.Code != 401 || errorCode(t, w) != "login_required" {
		t.Fatalf("logged out: %d %s", w.Code, w.Body)
	}
	cookie := login(t, s, inbox, testPhone)
	if u := decode[auth.User](t, call(s, "GET", "/api/v1/auth/me", "", cookie), 200); u.Phone != testPhone {
		t.Fatalf("me = %+v", u)
	}
	w := call(s, "POST", "/api/v1/auth/logout", "", cookie)
	if w.Code != 204 || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("logout: %d %v", w.Code, w.Result().Cookies())
	}
	if w := call(s, "GET", "/api/v1/auth/me", "", cookie); w.Code != 401 {
		t.Fatalf("the old cookie still works: %d", w.Code)
	}
}

// HttpOnly is what stops JavaScript from reading the cookie.
func TestSessionCookieFlags(t *testing.T) {
	for _, development := range []bool{true, false} {
		s, inbox := withInbox(t, func(d *Deps) { d.Development = development })
		c := login(t, s, inbox, testPhone)
		if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Secure == development || c.MaxAge != 30*24*3600 {
			t.Errorf("development=%v: %+v", development, c)
		}
	}
}

func TestBadPhoneIsRefusedBeforeSending(t *testing.T) {
	s, inbox := withInbox(t, nil)
	inbox.Fail = errors.New("must not be called")
	for _, phone := range []string{"", "9812345678", "+919812345678", "+9779112345678"} {
		if w := call(s, "POST", "/api/v1/auth/otp/send", `{"phone":"`+phone+`"}`, nil); w.Code != 400 || errorCode(t, w) != "invalid_request" {
			t.Errorf("%q: %d %s", phone, w.Code, w.Body)
		}
	}
}

func TestFailedSMSIs503(t *testing.T) {
	s, inbox := withInbox(t, nil)
	for _, err := range []error{errors.New("down"), auth.ErrNoBalance} {
		inbox.Fail = err
		if w := call(s, "POST", "/api/v1/auth/otp/send", `{"phone":"`+testPhone+`"}`, nil); w.Code != 503 || errorCode(t, w) != "try_again" {
			t.Errorf("%v: %d %s", err, w.Code, w.Body)
		}
	}
}

func TestWrongCodeIs400(t *testing.T) {
	s, _ := withInbox(t, nil)
	w := call(s, "POST", "/api/v1/auth/otp/verify", `{"phone":"`+testPhone+`","code":"000000"}`, nil)
	if w.Code != 400 || errorCode(t, w) != "invalid_request" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

func TestLimitHitIs429WithRetryAfter(t *testing.T) {
	s, _ := withInbox(t, nil)
	send := func() *httptest.ResponseRecorder {
		return call(s, "POST", "/api/v1/auth/otp/send", `{"phone":"`+testPhone+`"}`, nil)
	}
	for i := range 3 {
		if w := send(); w.Code != 202 {
			t.Fatalf("send %d: %d", i+1, w.Code)
		}
	}
	w := send()
	wait, err := strconv.Atoi(w.Header().Get("Retry-After"))
	if w.Code != 429 || errorCode(t, w) != "too_many_requests" || err != nil || wait < 590 || wait > 600 {
		t.Fatalf("%d Retry-After=%q %s", w.Code, w.Header().Get("Retry-After"), w.Body)
	}
}

func TestBrowsingLimitCountsUsersApart(t *testing.T) {
	s, inbox := withInbox(t, func(d *Deps) { d.Limits.Browse.Count = 2 })
	cookie := login(t, s, inbox, testPhone)
	browse := func(c *http.Cookie) int { return call(s, "GET", "/api/v1/events", "", c).Code }
	for i, want := range []int{200, 200, 429} {
		if got := browse(nil); got != want {
			t.Errorf("guest request %d: %d, want %d", i+1, got, want)
		}
	}
	// Same address, but a logged-in user has their own count.
	for i, want := range []int{200, 200, 429} {
		if got := browse(cookie); got != want {
			t.Errorf("user request %d: %d, want %d", i+1, got, want)
		}
	}
}

func TestOriginCheck(t *testing.T) {
	s, _ := withInbox(t, nil)
	for origin, want := range map[string]int{testOrigin: 401, "https://evil.example": 403, "": 403, "null": 403} {
		r := httptest.NewRequest("POST", "/api/v1/auth/logout", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("origin %q: %d, want %d", origin, w.Code, want)
		}
	}
}

func TestClientIP(t *testing.T) {
	s := &Server{Deps: Deps{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}}
	for _, tc := range []struct{ remote, forwarded, want string }{
		{"203.0.113.9:1234", "", "203.0.113.9"},
		{"203.0.113.9:1234", "1.1.1.1", "203.0.113.9"},             // not our proxy: ignore the header
		{"10.0.0.1:1234", "198.51.100.7", "198.51.100.7"},          // our proxy
		{"10.0.0.1:1234", "1.1.1.1, 198.51.100.7", "198.51.100.7"}, // the left one is faked
		{"10.0.0.1:1234", "198.51.100.7, 10.0.0.2", "198.51.100.7"},
		{"10.0.0.1:1234", "198.51.100.7, junk", "10.0.0.1"},
		{"10.0.0.1:1234", "", "10.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.remote
		if tc.forwarded != "" {
			r.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		if got := s.clientIP(r); got != tc.want {
			t.Errorf("%s via %q: %s, want %s", tc.remote, tc.forwarded, got, tc.want)
		}
	}
}
