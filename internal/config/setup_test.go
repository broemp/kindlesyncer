package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFirstRunDefaultsAndOptionalProviders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"books":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(name string) (string, bool) {
		switch name {
		case "KINDLESYNCER_API_TOKEN":
			return "admin", true
		case "KINDLESYNCER_MASTER_KEY_FILE":
			return "/private/master.key", true
		}
		return "", false
	}
	creds, err := cfg.Credentials(lookup)
	if err != nil || creds.APIToken != "admin" || creds.MasterKeyFile != "/private/master.key" || creds.AmazonCookie != "" || creds.KosyncKey != "" {
		t.Fatal("first-run credentials", err)
	}
	for _, extra := range []string{"KINDLESYNCER_AMAZON_COOKIE", "KINDLESYNCER_AMAZON_TOKEN", "KINDLESYNCER_KOSYNC_URL", "KINDLESYNCER_KOSYNC_USER", "KINDLESYNCER_KOSYNC_KEY"} {
		if _, err = cfg.Credentials(func(name string) (string, bool) {
			if name == extra {
				return "partial", true
			}
			return lookup(name)
		}); err == nil {
			t.Fatal("partial provider environment accepted", extra)
		}
	}
}
