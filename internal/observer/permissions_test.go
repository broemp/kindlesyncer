package observer

import (
	"context"
	"os"
	"testing"

	"kindlesyncer/internal/config"
)

func TestExistingDatabasePermissionsUnchanged(t *testing.T) {
	c := testConfig(t)
	if err := os.WriteFile(c.Database, nil, 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(c.Database, 0640); err != nil {
		t.Fatal(err)
	}
	o, err := New(c, func(context.Context, config.BookMapping) map[string]any { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	info, err := os.Stat(c.Database)
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("permissions: %v %v", info, err)
	}
}
