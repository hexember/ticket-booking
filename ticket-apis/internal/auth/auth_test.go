package auth_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hexember/ticket-booking/ticket-apis/internal/auth"
	"github.com/hexember/ticket-booking/ticket-apis/internal/testutil"
)

const phone = "+9779812345678"

func setup(t *testing.T) (*auth.Service, *testutil.Inbox, testutil.Env) {
	env := testutil.Setup(t)
	inbox := &testutil.Inbox{}
	return auth.New(env.Pool, env.Redis, env.Prefix, "a-key-only-for-tests-0123456789ab", inbox), inbox, env
}

func wrong(code string) string {
	if code == "000000" {
		return "000001"
	}
	return "000000"
}

func TestCodeWorksOnce(t *testing.T) {
	s, inbox, _ := setup(t)
	if err := s.SendCode(t.Context(), phone); err != nil {
		t.Fatal(err)
	}
	code := inbox.LastCode(t)
	u, token, err := s.VerifyCode(t.Context(), phone, code)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := s.SessionUser(t.Context(), token); id != u.ID || err != nil {
		t.Fatalf("session: %d, %v", id, err)
	}
	if _, _, err := s.VerifyCode(t.Context(), phone, code); !errors.Is(err, auth.ErrWrongCode) {
		t.Fatalf("second use: %v", err)
	}

	// The same number gets the same account.
	if err := s.SendCode(t.Context(), phone); err != nil {
		t.Fatal(err)
	}
	if again, _, err := s.VerifyCode(t.Context(), phone, inbox.LastCode(t)); again.ID != u.ID || err != nil {
		t.Fatalf("second login: user %d, %v; want %d", again.ID, err, u.ID)
	}
}

func TestFiveWrongTriesCancelTheCode(t *testing.T) {
	s, inbox, _ := setup(t)
	for tries, wantOK := range map[int]bool{4: true, 5: false} {
		if err := s.SendCode(t.Context(), phone); err != nil {
			t.Fatal(err)
		}
		code := inbox.LastCode(t)
		for range tries {
			if _, _, err := s.VerifyCode(t.Context(), phone, wrong(code)); !errors.Is(err, auth.ErrWrongCode) {
				t.Fatal(err)
			}
		}
		if _, _, err := s.VerifyCode(t.Context(), phone, code); (err == nil) != wantOK {
			t.Errorf("right code after %d wrong tries: %v", tries, err)
		}
	}
}

func TestParallelUseOfOneCode(t *testing.T) {
	s, inbox, _ := setup(t)
	if err := s.SendCode(t.Context(), phone); err != nil {
		t.Fatal(err)
	}
	code := inbox.LastCode(t)
	var wins atomic.Int64
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if _, _, err := s.VerifyCode(t.Context(), phone, code); err == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d logins from one code", wins.Load())
	}
}

func TestExpiredCode(t *testing.T) {
	s, inbox, env := setup(t)
	if err := s.SendCode(t.Context(), phone); err != nil {
		t.Fatal(err)
	}
	key := env.Prefix + "otp:" + phone
	ttl := env.Redis.PTTL(t.Context(), key).Val()
	if ttl > 5*time.Minute || ttl < 5*time.Minute-10*time.Second {
		t.Fatalf("code lives for %v, want 5 minutes", ttl)
	}
	// Bring the end closer instead of waiting five minutes for it.
	env.Redis.PExpire(t.Context(), key, 50*time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	if _, _, err := s.VerifyCode(t.Context(), phone, inbox.LastCode(t)); !errors.Is(err, auth.ErrWrongCode) {
		t.Fatal(err)
	}
}

func TestFailedSendForgetsTheCode(t *testing.T) {
	s, inbox, env := setup(t)
	inbox.Fail = errors.New("provider down")
	if err := s.SendCode(t.Context(), phone); err == nil {
		t.Fatal("want an error")
	}
	if n := env.Redis.Exists(t.Context(), env.Prefix+"otp:"+phone).Val(); n != 0 {
		t.Fatal("the code is still stored")
	}
}

func TestRedisHoldsNeitherCodesNorTokens(t *testing.T) {
	s, inbox, env := setup(t)
	if err := s.SendCode(t.Context(), phone); err != nil {
		t.Fatal(err)
	}
	code := inbox.LastCode(t)
	for _, v := range env.Redis.HGetAll(t.Context(), env.Prefix+"otp:"+phone).Val() {
		if v == code {
			t.Error("the code is stored in the clear")
		}
	}
	_, token, err := s.VerifyCode(t.Context(), phone, code)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) != 43 { // 32 bytes in base64
		t.Errorf("token has %d characters", len(token))
	}
	if n := env.Redis.Exists(t.Context(), env.Prefix+"session:"+token).Val(); n != 0 {
		t.Error("the token is stored in the clear")
	}
}
