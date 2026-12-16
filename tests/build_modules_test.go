package tests

import (
	"testing"

	"webtyp.com/appkit/backend"
	"webtyp.com/orm"
	"webtyp.com/storage/mem"
)

func TestBuildModules_SetsSignedInBrowserCount(t *testing.T) {
	app, b, s := kit()
	d, err := backend.BuildModules(app, b, s, orm.New(mem.New()))
	if err != nil {
		t.Fatalf("BuildModules: %v", err)
	}
	if d.SignedInBrowserCount == nil {
		t.Fatal("Deps.SignedInBrowserCount is nil, want non-nil")
	}
	if got := d.SignedInBrowserCount(); got != 0 {
		t.Fatalf("SignedInBrowserCount() = %d, want 0", got)
	}
}
