package migrations_test

import (
	"testing"

	"github.com/hexember/ticket-booking/ticket-apis/internal/testutil"
	"github.com/hexember/ticket-booking/ticket-apis/migrations"
)

func TestUpDownUp(t *testing.T) {
	env := testutil.Setup(t) // has already migrated up
	tables := func() (n int) {
		t.Helper()
		err := env.Pool.QueryRow(t.Context(), `
			SELECT count(*) FROM information_schema.tables
			WHERE table_schema = 'public' AND table_name <> 'schema_migrations'`).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := tables(); n != 9 {
		t.Fatalf("after up: %d tables, want 9", n)
	}
	if err := migrations.Down(env.DatabaseURL); err != nil {
		t.Fatal(err)
	}
	if n := tables(); n != 0 {
		t.Fatalf("after down: %d tables, want 0", n)
	}
	if err := migrations.Up(env.DatabaseURL); err != nil {
		t.Fatal(err)
	}
	if n := tables(); n != 9 {
		t.Fatalf("after the second up: %d tables, want 9", n)
	}
}
