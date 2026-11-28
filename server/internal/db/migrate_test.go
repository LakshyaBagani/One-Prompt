package db_test

import (
	"context"
	"io/fs"
	"strings"
	"testing"

	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
	"github.com/LakshyaBagani/One-Prompt/server/internal/testutil"
	"github.com/LakshyaBagani/One-Prompt/server/migrations"
)

// A database created by the Node server: Prisma ran its migrations and
// recorded them in _prisma_migrations. The Go migrator must not re-run them,
// must keep the data, and must only add the new tables.
func TestMigrateBaselinesAPrismaDatabase(t *testing.T) {
	ctx := context.Background()
	pool, err := db.Connect(ctx, testutil.DatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if _, err := pool.Exec(ctx, `CREATE TABLE "_prisma_migrations" (
		id VARCHAR(36) PRIMARY KEY, checksum VARCHAR(64) NOT NULL, finished_at TIMESTAMPTZ,
		migration_name VARCHAR(255) NOT NULL, logs TEXT, rolled_back_at TIMESTAMPTZ,
		started_at TIMESTAMPTZ NOT NULL DEFAULT now(), applied_steps_count INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	entries, _ := fs.ReadDir(migrations.FS, ".")
	prismaCount := 0
	for i, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".sql")
		if !strings.HasSuffix(e.Name(), ".sql") || name >= "20261128000000" {
			continue // the Go-only migrations
		}
		body, _ := fs.ReadFile(migrations.FS, e.Name())
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			t.Fatalf("prisma migration %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO "_prisma_migrations" (id, checksum, finished_at, migration_name, applied_steps_count)
			VALUES ($1, 'x', now(), $2, 1)`, strings.Repeat("0", 35)+string(rune('a'+i%26)), name); err != nil {
			t.Fatal(err)
		}
		prismaCount++
	}
	if _, err := pool.Exec(ctx, `INSERT INTO "User" ("email","password","name","OTPCode") VALUES ('old@example.com','h','Old','')`); err != nil {
		t.Fatal(err)
	}

	applied, err := db.Migrate(ctx, pool, migrations.FS, testutil.Logger())
	if err != nil {
		t.Fatal(err)
	}
	// Only the migrations added with the Go server run.
	goOnly := []string{"20261128000000_scheduled_posts", "20261128120000_ai_usage"}
	if strings.Join(applied, ",") != strings.Join(goOnly, ",") {
		t.Fatalf("applied %v, want only %v", applied, goOnly)
	}
	var recorded int
	pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&recorded) //nolint:errcheck
	if recorded != prismaCount+len(goOnly) {
		t.Fatalf("schema_migrations has %d rows, want %d", recorded, prismaCount+len(goOnly))
	}
	var email string
	if err := pool.QueryRow(ctx, `SELECT email FROM "User"`).Scan(&email); err != nil || email != "old@example.com" {
		t.Fatalf("existing data lost: %q %v", email, err)
	}
	again, err := db.Migrate(ctx, pool, migrations.FS, testutil.Logger())
	if err != nil || len(again) != 0 {
		t.Fatalf("second run applied %v, %v", again, err)
	}
}

func TestMigrateFreshDatabase(t *testing.T) {
	pool := testutil.NewDB(t)
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public'
		AND table_name IN ('User','UserShare','linkedinData','LinkedinAccessToken','TwitterAccessToken','SocialAccount','ScheduledPost','ScheduledPostMedia')`).Scan(&n); err != nil || n != 8 {
		t.Fatalf("tables = %d, %v", n, err)
	}
}

func TestTimestampsAreStoredInUTC(t *testing.T) {
	pool := testutil.NewDB(t)
	store := db.NewStore(pool)
	ctx := context.Background()
	// Session time zone of the server may not be UTC; Connect pins it.
	u, _ := store.CreateUser(ctx, "Tz", "tz@example.com", "h")
	if _, err := store.CreateShare(ctx, u.ID, "hi", "Twitter", ""); err != nil {
		t.Fatal(err)
	}
	var drift float64
	pool.QueryRow(ctx, `SELECT abs(extract(epoch from ("createdAt" - (now() at time zone 'utc'))))::float8 FROM "UserShare"`).Scan(&drift) //nolint:errcheck
	if drift > 60 {
		t.Fatalf("createdAt is %v seconds away from UTC now", drift)
	}
	shares, _ := store.ListShares(ctx, u.ID)
	if shares[0].PostID != nil {
		t.Fatal("empty post id must be stored as NULL")
	}
}
