// Package auth handles login codes, text messages, sessions and users.
package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const (
	codeTTL       = 5 * time.Minute
	maxWrongTries = 5
	SessionTTL    = 30 * 24 * time.Hour
	storeTimeout  = time.Second
)

var (
	ErrWrongCode = errors.New("wrong or expired code")
	ErrNoSession = errors.New("no valid session")

	//go:embed verify_code.lua
	verifyCodeLua string
	verifyCode    = redis.NewScript(verifyCodeLua)

	//go:embed forget_code.lua
	forgetCodeLua string
	forgetCode    = redis.NewScript(forgetCodeLua)
)

type User struct {
	ID    int64  `json:"id,string"`
	Phone string `json:"phone"`
}

type Service struct {
	pool    *pgxpool.Pool
	rdb     *redis.Client
	prefix  string
	hmacKey []byte
	sms     SMSSender
	codeTTL time.Duration
}

// New needs an hmacKey that every Go server shares. A bare hash of a 6-digit
// code could be undone by trying all million codes.
func New(pool *pgxpool.Pool, rdb *redis.Client, prefix, hmacKey string, sms SMSSender) *Service {
	return &Service{pool: pool, rdb: rdb, prefix: prefix, hmacKey: []byte(hmacKey), sms: sms, codeTTL: codeTTL}
}

// CodeMessage is plain English letters and well under 160 characters, so it
// stays one SMS.
func CodeMessage(code string) string {
	return "Your ticket booking code is " + code + ". It expires in 5 minutes."
}

// NewCode returns 6 random digits.
func NewCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n), nil
}

func (s *Service) codeKey(phone string) string { return s.prefix + "otp:" + phone }

func (s *Service) codeHMAC(phone, code string) string {
	m := hmac.New(sha256.New, s.hmacKey)
	m.Write([]byte(phone + ":" + code))
	return hex.EncodeToString(m.Sum(nil))
}

// SendCode stores a new code and texts it. The code replaces any older one.
func (s *Service) SendCode(ctx context.Context, phone string) error {
	if err := CheckPhone(phone); err != nil {
		return err
	}
	code, err := NewCode()
	if err != nil {
		return err
	}
	// Carry on if the browser leaves: the SMS may already be on its way.
	ctx = context.WithoutCancel(ctx)
	key, sum := s.codeKey(phone), s.codeHMAC(phone, code)

	storeCtx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	_, err = s.rdb.TxPipelined(storeCtx, func(p redis.Pipeliner) error {
		p.Del(storeCtx, key)
		p.HSet(storeCtx, key, "hmac", sum)
		p.PExpire(storeCtx, key, s.codeTTL)
		return nil
	})
	if err != nil {
		return fmt.Errorf("store code: %w", err)
	}

	if err := s.sms.Send(ctx, phone, CodeMessage(code)); err != nil {
		cleanCtx, cancel := context.WithTimeout(ctx, storeTimeout)
		defer cancel()
		return errors.Join(err, forgetCode.Run(cleanCtx, s.rdb, []string{key}, sum).Err())
	}
	return nil
}

// VerifyCode checks a code, creates the account if it is new, and opens a
// session. The token goes into the cookie and is stored nowhere else.
func (s *Service) VerifyCode(ctx context.Context, phone, code string) (User, string, error) {
	if err := CheckPhone(phone); err != nil {
		return User{}, "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*storeTimeout)
	defer cancel()
	ok, err := verifyCode.Run(ctx, s.rdb, []string{s.codeKey(phone)}, s.codeHMAC(phone, code), maxWrongTries).Int()
	if err != nil {
		return User{}, "", fmt.Errorf("verify code: %w", err)
	}
	if ok != 1 {
		return User{}, "", ErrWrongCode
	}
	u := User{Phone: phone}
	err = s.pool.QueryRow(ctx, `
		INSERT INTO users (phone) VALUES ($1)
		ON CONFLICT (phone) DO UPDATE SET phone = excluded.phone
		RETURNING id`, phone).Scan(&u.ID)
	if err != nil {
		return User{}, "", fmt.Errorf("save user: %w", err)
	}
	token, err := s.OpenSession(ctx, u.ID)
	return u, token, err
}

// sessionKey uses a hash, so reading Redis does not give anyone a login.
func (s *Service) sessionKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return s.prefix + "session:" + hex.EncodeToString(sum[:])
}

func (s *Service) OpenSession(ctx context.Context, userID int64) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	if err := s.rdb.Set(ctx, s.sessionKey(token), userID, SessionTTL).Err(); err != nil {
		return "", fmt.Errorf("store session: %w", err)
	}
	return token, nil
}

// SessionUser returns the user ID behind a token, or ErrNoSession.
func (s *Service) SessionUser(ctx context.Context, token string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	v, err := s.rdb.Get(ctx, s.sessionKey(token)).Result()
	if errors.Is(err, redis.Nil) {
		return 0, ErrNoSession
	}
	if err != nil {
		return 0, fmt.Errorf("read session: %w", err)
	}
	return strconv.ParseInt(v, 10, 64)
}

func (s *Service) CloseSession(ctx context.Context, token string) error {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	return s.rdb.Del(ctx, s.sessionKey(token)).Err()
}

func (s *Service) User(ctx context.Context, id int64) (User, error) {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	u := User{ID: id}
	err := s.pool.QueryRow(ctx, `SELECT phone FROM users WHERE id = $1`, id).Scan(&u.Phone)
	return u, err
}
