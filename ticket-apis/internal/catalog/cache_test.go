package catalog

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestCacheLoadsOncePerMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var loads atomic.Int64
		c := newCache(time.Minute, func(context.Context, string) (int64, error) {
			time.Sleep(100 * time.Millisecond)
			return loads.Add(1), nil
		})
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() {
				if v, err := c.get(t.Context(), "a"); v != 1 || err != nil {
					t.Errorf("got %d, %v", v, err)
				}
			})
		}
		wg.Wait()
		time.Sleep(59 * time.Second)
		if v, _ := c.get(t.Context(), "a"); v != 1 {
			t.Errorf("reloaded too early: %d", v)
		}
		time.Sleep(2 * time.Second)
		if v, _ := c.get(t.Context(), "a"); v != 2 {
			t.Errorf("not reloaded after a minute: %d", v)
		}
	})
}

func TestCacheForgetsFailures(t *testing.T) {
	fail := true
	c := newCache(time.Minute, func(context.Context, string) (int, error) {
		if fail {
			return 0, errors.New("down")
		}
		return 7, nil
	})
	if _, err := c.get(t.Context(), "a"); err == nil {
		t.Fatal("want an error")
	}
	fail = false
	if v, err := c.get(t.Context(), "a"); v != 7 || err != nil {
		t.Fatalf("got %d, %v", v, err)
	}
}

func TestCacheCallerCanGiveUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCache(time.Minute, func(context.Context, string) (int, error) {
			time.Sleep(500 * time.Millisecond)
			return 7, nil
		})
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()
		if _, err := c.get(ctx, "a"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v", err)
		}
		if v, err := c.get(t.Context(), "a"); v != 7 || err != nil {
			t.Fatalf("the load should have carried on: %d, %v", v, err)
		}
	})
}
