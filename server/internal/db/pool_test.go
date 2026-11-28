package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestIsTransactionPooler(t *testing.T) {
	for url, want := range map[string]bool{
		"postgresql://app@ep-example-123456-pooler.us-east-2.aws.neon.tech/neondb?sslmode=require&channel_binding=require": true,
		"postgresql://app@ep-example-123456.us-east-2.aws.neon.tech/neondb?sslmode=require":                                false,
		"postgresql://app@db.example.com/app?pgbouncer=true":                                                               true,
		"postgresql://localhost:5432/postgres":                                                                             false,
		"postgresql://app@pooler.example.com/app":                                                                          false,
	} {
		if got := IsTransactionPooler(url); got != want {
			t.Errorf("IsTransactionPooler(%q) = %v, want %v", url, got, want)
		}
	}
}

func TestExecMode(t *testing.T) {
	if m, _ := execMode("auto", true); m != pgx.QueryExecModeCacheDescribe {
		t.Errorf("auto behind a pooler = %v, want cache_describe", m)
	}
	if m, _ := execMode("", false); m != 0 {
		t.Errorf("auto on a direct connection = %v, want the pgx default", m)
	}
	if m, _ := execMode("simple_protocol", true); m != pgx.QueryExecModeSimpleProtocol {
		t.Errorf("explicit mode = %v", m)
	}
	if _, err := execMode("bogus", false); err == nil {
		t.Error("unknown mode must be refused")
	}
}
