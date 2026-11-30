package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	base := `{"books":[{"id":"book","asin":"B000000000","kosync_document":"doc_1"}],"api_token_env":"A","amazon_cookie_env":"B","amazon_token_env":"C","kosync_url_env":"D","kosync_user_env":"E","kosync_key_env":"F"}`
	p := filepath.Join(t.TempDir(), "config")
	check := func(s string, ok bool) {
		t.Helper()
		if e := os.WriteFile(p, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
		_, e := Load(p)
		if (e == nil) != ok {
			t.Fatalf("success=%v: %v", ok, e)
		}
	}
	check(base, true)
	check(strings.Replace(base, `"books":[`, `"host":"::ffff:127.0.0.1","books":[`, 1), false)
	for _, s := range []string{strings.Replace(base, `B000000000`, `bad`, 1), strings.Replace(base, `doc_1`, `../doc`, 1), strings.Replace(base, `"books":`, `"unknown":1,"books":`, 1), strings.Replace(base, `"books":[`, `"port":true,"books":[`, 1), strings.Replace(base, `"books":[`, `"host":"0.0.0.0","books":[`, 1), strings.Replace(base, `"books":[`, `"interval_seconds":29,"books":[`, 1), strings.Replace(base, `"books":[`, `"books":null,"unused":[`, 1), strings.Repeat(" ", 256001)} {
		check(s, false)
	}
	c, e := Load(p)
	_ = c
	_ = e
	if e := os.WriteFile(p, []byte(base), 0600); e != nil {
		t.Fatal(e)
	}
	c, e = Load(p)
	if e != nil {
		t.Fatal(e)
	}
	if c.Port != 8765 || c.IntervalSeconds != 300 {
		t.Fatal(c)
	}
	if _, e = c.Credentials(func(string) (string, bool) { return "", false }); e == nil {
		t.Fatal("missing credentials")
	}
	creds, e := c.Credentials(func(name string) (string, bool) {
		switch name {
		case "A", "B", "C", "D", "E", "F", "KINDLESYNCER_MASTER_KEY_FILE":
			return "secret", true
		default:
			return "", false
		}
	})
	if e != nil || creds.APIToken != "secret" {
		t.Fatal(e)
	}
}
