package tests

import (
	"errors"
	"testing"

	"webtyp.com/appkit/backend"
	"webtyp.com/appkit/browser"
	"webtyp.com/crud"
	"webtyp.com/dbsync"
	"webtyp.com/ddl"
	"webtyp.com/model"
	"webtyp.com/router"
	"webtyp.com/router/backend/mock"
	"webtyp.com/storage"
	"webtyp.com/storage/mem"
)

// offlinePart is a module whose fake table devices keep.
func offlinePart() backend.Module {
	p := part("fake", returns(fakeOps{}))
	p.Offline = func(backend.Deps) ([]dbsync.Rule, error) {
		return []dbsync.Rule{{Model: func() model.Model { return &fakeModel{} }, Resource: "fake"}}, nil
	}
	return p
}

// A module that works offline is served to devices: the sync routes answer a signed-in person.
func TestOfflineModuleIsServedToDevices(t *testing.T) {
	app, b, s := kit(offlinePart())
	built := build(t, app, b, s)
	r := &mock.Router{}
	r.Configure(mock.Config{Authn: fakeAuthn("u1"), Authorize: allowFakeRead})
	if err := built.Mount(r); err != nil {
		t.Fatalf("Mount: %v", err)
	}
	ctx := &mock.Context{InMethod: "GET", InPath: dbsync.DefaultPrefix + "/head"}
	r.Invoke("GET", dbsync.DefaultPrefix+"/head", ctx)
	if ctx.Status != 0 && ctx.Status != 200 {
		t.Fatalf("GET head = %d %s, want 200", ctx.Status, ctx.ResponseBody())
	}
}

// noTx is a database that cannot run a transaction: it cannot log changes.
type noTx struct{ storage.Conn }

// An offline module on a database that cannot log changes refuses to start, naming why.
func TestOfflineNeedsADatabaseThatLogsChanges(t *testing.T) {
	app, b, s := kit(offlinePart())
	s.Database = func(string) (storage.Conn, error) { return noTx{mem.New()}, nil }
	_, err := backend.Build(app, b, s, backend.Locations{Database: "mem"}, ddl.Schema{})
	if !errors.Is(err, backend.ErrNoChangeLog) {
		t.Fatalf("Build = %v, want ErrNoChangeLog", err)
	}
}

// A write sent twice with the same Idempotency-Key runs once: a write queued offline may arrive twice.
func TestRepeatedWriteRunsOnce(t *testing.T) {
	app, b, s := kit(part("fake", returns(fakeOps{})))
	runs := 0
	b.Routes = func(r router.Router) {
		r.Post("/count", func(ctx router.Context) { runs++; ctx.Write([]byte("{}")) }).Authenticated()
	}
	built := build(t, app, b, s)
	r := &mock.Router{}
	r.Configure(mock.Config{Authn: fakeAuthn("u1")}) // the store keeps answers per person: an anonymous write passes through
	if err := built.Mount(r); err != nil {
		t.Fatalf("Mount: %v", err)
	}
	for i := 0; i < 2; i++ {
		ctx := &mock.Context{InMethod: "POST", InPath: "/count", InBody: []byte("{}")}
		ctx.SetHeader(router.HeaderIdempotencyKey, "m1")
		r.Invoke("POST", "/count", ctx)
	}
	if runs != 1 {
		t.Fatalf("the handler ran %d times, want 1", runs)
	}
}

// A browser module gives both Offline and Tables, or neither; an offline app gives the browser database and device.
func TestOfflineBrowserModuleIsWhole(t *testing.T) {
	offline := func(browser.OfflineDeps) (crud.Module, error) { return fakeOps{}, nil }
	half := browser.Module{Name: "fake", Offline: offline}
	app, b := browserKit(half)
	if _, err := newSession(app, b); !errors.Is(err, browser.ErrOfflineHalf) {
		t.Fatalf("Offline without Tables = %v, want ErrOfflineHalf", err)
	}
	screensOnly := browser.Module{Name: "fake", LocalScreens: true}
	app, b = browserKit(screensOnly)
	if _, err := newSession(app, b); !errors.Is(err, browser.ErrLocalScreensNeedOffline) {
		t.Fatalf("LocalScreens without Offline = %v, want ErrLocalScreensNeedOffline", err)
	}
	whole := browser.Module{Name: "fake", Offline: offline, Tables: []func() model.Model{func() model.Model { return &fakeModel{} }}}
	app, b = browserKit(whole)
	if _, err := newSession(app, b); !errors.Is(err, browser.ErrNoLocal) {
		t.Fatalf("no Browser.Local = %v, want ErrNoLocal", err)
	}
	b.Local = func(string, ...model.Model) (storage.Conn, error) { return nil, nil }
	if _, err := newSession(app, b); !errors.Is(err, browser.ErrNoDevice) {
		t.Fatalf("no Browser.Device = %v, want ErrNoDevice", err)
	}
}

// A rule's Scope runs after the modules are built: the Deps given to Offline find them (D22).
func TestOfflineRulesFindModulesBuiltLater(t *testing.T) {
	var got backend.Deps
	p := offlinePart()
	p.Offline = func(d backend.Deps) ([]dbsync.Rule, error) {
		got = d
		return []dbsync.Rule{{Model: func() model.Model { return &fakeModel{} }, Resource: "fake"}}, nil
	}
	app, b, s := kit(p)
	build(t, app, b, s)
	if _, err := backend.FindBuiltModule(got, "fake"); err != nil {
		t.Fatalf("the Deps given to Offline must find the modules built after: %v", err)
	}
}
