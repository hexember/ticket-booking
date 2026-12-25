package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/hexember/ticket-booking/ticket-apis/internal/auth"
)

const (
	sessionCookie = "session"
	maxBody       = 16 << 10
)

// userHandler is a handler that only runs for a logged-in user.
type userHandler func(w http.ResponseWriter, r *http.Request, userID int64)

// checkOrigin refuses changes that another website asked the browser for.
func (s *Server) checkOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		if (!safe || r.Header.Get("Upgrade") != "") && !slices.Contains(s.AllowedOrigins, r.Header.Get("Origin")) {
			writeError(w, http.StatusForbidden, codeOriginNotAllowed, "Requests from this site are not allowed.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// session returns the user behind the cookie, or auth.ErrNoSession.
func (s *Server) session(r *http.Request) (int64, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return 0, auth.ErrNoSession
	}
	return s.Auth.SessionUser(r.Context(), c.Value)
}

// loggedIn runs h only with a valid session, and counts by user.
func (s *Server) loggedIn(name string, l Limit, h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := s.session(r)
		if errors.Is(err, auth.ErrNoSession) {
			writeError(w, http.StatusUnauthorized, codeLoginRequired, "Please log in first.")
			return
		}
		if err != nil {
			s.unavailable(w, r, err)
			return
		}
		if s.allow(w, r, name, "user:"+strconv.FormatInt(user, 10), l) {
			h(w, r, user)
		}
	}
}

// browsing runs h for anyone. userID is 0 for a guest. Guests are counted by
// address and everyone else by user, because a mobile provider can put
// hundreds of people behind one address.
func (s *Server) browsing(h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := s.session(r)
		if err != nil && !errors.Is(err, auth.ErrNoSession) {
			s.unavailable(w, r, err)
			return
		}
		subject := "ip:" + s.clientIP(r)
		if user != 0 {
			subject = "user:" + strconv.FormatInt(user, 10)
		}
		if s.allow(w, r, "browse", subject, s.Limits.Browse) {
			h(w, r, user)
		}
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, codeInvalidRequest, "The request body is not valid JSON.")
		return false
	}
	return true
}

func (s *Server) sendCode(w http.ResponseWriter, r *http.Request) {
	var body struct{ Phone string }
	if !readJSON(w, r, &body) {
		return
	}
	if auth.CheckPhone(body.Phone) != nil {
		s.badPhone(w)
		return
	}
	// The address goes first, so one noisy address cannot use up the tries of
	// other people's numbers.
	if !s.allow(w, r, "send", "ip:"+s.clientIP(r), s.Limits.SendIP) ||
		!s.allow(w, r, "send", "phone:"+body.Phone, s.Limits.SendPhone) {
		return
	}
	if err := s.Auth.SendCode(r.Context(), body.Phone); err != nil {
		if errors.Is(err, auth.ErrNoBalance) {
			s.log.Error("NEEDS ATTENTION: nobody can log in until the SMS account is topped up", "err", err)
		} else {
			s.log.Error("login code not sent", "to", auth.MaskPhone(body.Phone), "err", err)
		}
		writeError(w, http.StatusServiceUnavailable, codeTryAgain, "We could not send the code. Please try again.")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "sent"})
}

func (s *Server) verifyCode(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "verify", "ip:"+s.clientIP(r), s.Limits.VerifyIP) {
		return
	}
	var body struct{ Phone, Code string }
	if !readJSON(w, r, &body) {
		return
	}
	user, token, err := s.Auth.VerifyCode(r.Context(), body.Phone, body.Code)
	switch {
	case errors.Is(err, auth.ErrBadPhone):
		s.badPhone(w)
	case errors.Is(err, auth.ErrWrongCode):
		writeError(w, http.StatusBadRequest, codeInvalidRequest, "That code is wrong or has expired.")
	case err != nil:
		s.unavailable(w, r, err)
	default:
		s.setSessionCookie(w, token, int(auth.SessionTTL.Seconds()))
		writeJSON(w, http.StatusOK, user)
	}
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, userID int64) {
	user, err := s.Auth.User(r.Context(), userID)
	if err != nil {
		s.unavailable(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, _ int64) {
	c, _ := r.Cookie(sessionCookie) // loggedIn has checked it is there
	if err := s.Auth.CloseSession(r.Context(), c.Value); err != nil {
		s.unavailable(w, r, err)
		return
	}
	s.setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		// Safari refuses secure cookies on plain http://localhost.
		Secure: !s.Development,
	})
}

func (s *Server) badPhone(w http.ResponseWriter) {
	writeError(w, http.StatusBadRequest, codeInvalidRequest,
		"Enter a Nepal mobile number: +977, then 10 digits starting with 96, 97 or 98.")
}
