package database

import (
	"strings"
	"testing"

	"github.com/lib/pq"
)

func TestParseURL(t *testing.T) {
	cfg, err := parseURL("postgresql://ola:p%40ss@ep-cool-1.eu-central-1.aws.neon.tech/neondb?sslmode=require&channel_binding=require")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "ep-cool-1.eu-central-1.aws.neon.tech" || cfg.Port != 5432 || cfg.User != "ola" || cfg.Password != "p@ss" || cfg.Database != "neondb" {
		t.Errorf("connects to %s:%d/%s as %s", cfg.Host, cfg.Port, cfg.Database, cfg.User)
	}
	if cfg.SSLMode != pq.SSLModeVerifyFull {
		t.Errorf("sslmode = %s", cfg.SSLMode)
	}
	if _, sent := cfg.Runtime["channel_binding"]; sent {
		t.Error("channel_binding is sent to the server")
	}
	if cfg, err := parseURL("postgres://a:b@localhost:5433/x?sslmode=disable"); err != nil || cfg.SSLMode != pq.SSLModeDisable || cfg.Port != 5433 {
		t.Errorf("local: %v", err)
	}
	for _, bad := range []string{
		"psql 'postgresql://ola:hunter2@host/db'", "ola:hunter2@host/db", "https://ola:hunter2@host/db", "postgresql:///hunter2",
		"postgresql://ola:hunter2@ep-cool-1-pooler.eu-central-1.aws.neon.tech/neondb", "postgresql://ola:hunter2@host/db?sslmode=maybe", "postgresql://ola:hunter2%@host/db",
	} {
		if _, err := parseURL(bad); err == nil {
			t.Errorf("accepted %q", bad)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the error gives away the password: %v", err)
		}
	}
}
