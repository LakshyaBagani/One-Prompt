package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeDatabaseURL(t *testing.T) {
	clean, schema, err := NormalizeDatabaseURL("postgresql://u:p@db.example.com:5432/app?schema=public&sslmode=require&connection_limit=5&pgbouncer=true")
	if err != nil {
		t.Fatal(err)
	}
	if schema != "public" || clean != "postgresql://u:p@db.example.com:5432/app?sslmode=require" {
		t.Fatalf("got %q %q", clean, schema)
	}
}

func TestLoadDotEnvDoesNotOverride(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	os.WriteFile(p, []byte("# comment\nOP_TEST_A=\"quoted value\"\nexport OP_TEST_B=plain # trailing\nOP_TEST_C=from-file\n"), 0o600) //nolint:errcheck
	t.Setenv("OP_TEST_C", "from-env")
	os.Unsetenv("OP_TEST_A")
	os.Unsetenv("OP_TEST_B")
	if err := LoadDotEnv(p); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("OP_TEST_A") != "quoted value" || os.Getenv("OP_TEST_B") != "plain" || os.Getenv("OP_TEST_C") != "from-env" {
		t.Fatalf("A=%q B=%q C=%q", os.Getenv("OP_TEST_A"), os.Getenv("OP_TEST_B"), os.Getenv("OP_TEST_C"))
	}
	os.Unsetenv("OP_TEST_A")
	os.Unsetenv("OP_TEST_B")
	if err := LoadDotEnv(filepath.Join(dir, "missing")); err != nil {
		t.Fatal("a missing .env is fine")
	}
}

func TestValidateRefusesDevFlagsInProduction(t *testing.T) {
	c := &Config{DatabaseURL: "x", JWTSecret: "y", Env: "production", DevLogEmailCodes: true, MockProvidersURL: "http://mock"}
	if err := c.Validate(); err == nil {
		t.Fatal("dev-only flags must be refused in production")
	}
	if err := (&Config{}).Validate(); err == nil {
		t.Fatal("missing DATABASE_URL / secret must be refused")
	}
	if err := (&Config{DatabaseURL: "x", JWTSecret: "y"}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyEnvNames(t *testing.T) {
	t.Setenv("MY_SERCET_KEY", "legacy")
	t.Setenv("SMPT_USER", "u")
	t.Setenv("CLIENT_ID", "li")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.JWTSecret != "legacy" || c.SMTPUser != "u" || c.LinkedIn.ClientID != "li" || c.Port != "3000" {
		t.Fatalf("config = %+v", c)
	}
}

func TestDatabaseSettings(t *testing.T) {
	t.Setenv("DIRECT_URL", "postgresql://u@direct.example.com/db")
	t.Setenv("DB_MAX_CONNS", "3")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.DirectURL != "postgresql://u@direct.example.com/db" || c.DBMaxConns != 3 || c.DBQueryExecMode != "auto" {
		t.Fatalf("db settings = %q %d %q", c.DirectURL, c.DBMaxConns, c.DBQueryExecMode)
	}
	t.Setenv("DB_MAX_CONNS", "many")
	if _, err := Load(); err == nil {
		t.Fatal("a non-numeric DB_MAX_CONNS must be refused")
	}
}
