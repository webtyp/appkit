---
PLAN: "feat: an offline module is built over browser.OfflineDeps and sees the ones built before it; only LocalScreens modules send their screens to the device (D22, D26)"
EXECUTOR: local
REVIEWER: none
---

> Read AGENTS.md at the repo root before any change.
> **Local execution:** when the delivery check passes, mark it 🟢 local in the F4 row of
> `veltylabs/mjosefa-cms/docs/OFFLINE_FIRST_MASTER_PLAN.md` and stop. Never push, tag or publish (skill `master-plan`
> «Local execution»). Keep the local work of other waves.

# appkit — what an offline module is built over, and which screens use the device (offline-first F4·4a)

Master: `veltylabs/mjosefa-cms/docs/OFFLINE_FIRST_MASTER_PLAN.md` (D22, D26). Independent of F4·1–F4·3. Next: F4·5 (the
modules) gives each `browser.Module` its `Offline`.

## Why

**D22** On the device, `clinical_encounter` needs what `appointment_booking` and `client_directory` provide (today's
agenda, the patient), exactly as on the server, where `backend.FindBuiltModule` hands one module another without
either importing the other. Today `browser.Module.Offline` gets only the database and the ids, and the modules are
built in `Browser.Modules` order. So `Offline` receives `browser.OfflineDeps{DB, IDs, Zone}` with `Module(name)`, and
appkit builds them in `App.Modules` order, like the server.

**D26** A module built on the device only to lend data (staff, catalog, patients, agenda) keeps its screens on the
server: its local copy holds only what the rules give (today's agenda, id + name + RUT), so an administration screen
over it would show partial data and queue its changes. Today every operation of a module with `Offline` goes to the
device. So `browser.Module` gains `LocalScreens bool`: true = its screens read and write the device's copy
(`clinical_encounter` now; booking and patients for reception in F6); the zero value lends only — the safe default.
Prior art: PowerSync, ElectricSQL and Zero read locally only what the sync rules declare and call the server for the
rest.

## Design gate

1. **Prior art:** `backend.Deps` + `backend.FindBuiltModule` (same shape, same order rule, same one-line assertion);
   PowerSync / ElectricSQL / Zero (local reads only for what is synced, D26).
2. **Novice-name test:** `browser.OfflineDeps`, `d.Module(name)`, `browser.ErrNoOfflineModule`, `Module.LocalScreens`,
   `browser.ErrLocalScreensNeedOffline`.
3. **Complexity ledger:** +1 type, +1 method, +2 errors, +2 fields, 2 private funcs; `Module.Offline` changes signature
   (no module uses it yet).
4. **Where it belongs:** `appkit/browser`, next to `Browser.Modules`.
5. **What it deletes:** the two-argument `Offline`.

`Module.Daily` wires D21, which `dbsync` has (`ClientConfig.Daily`, `Zone`) and `appkit` never passed: F4·5 declares
today's agenda and its patients there.

## Stage 1 — `browser` (apply exactly)

`browser.go`, `type Module`: the field becomes

```go
	Offline func(d OfflineDeps) (crud.Module, error)
```

and, after `Tables`:

```go
	// LocalScreens sends the module's screens to the device's copy (D26): they read and write there and work without
	// the server. false = the module is built on the device only to lend data to the offline modules after it; its
	// screens keep using the server. Needs Offline.
	LocalScreens bool
	// Daily are tables the device keeps like Tables, and copies again on the first sync of each day (D21): their rows
	// leave the person's scope with the passing of time (today's agenda, its patients). A table goes in Tables or in
	// Daily, never both.
	Daily []func() model.Model
```

The comment above `type Module`: «… and Tables, the same factories as its server rules» becomes «… and Tables and Daily,
the same factories as its server rules».

The comment above `type Module` ends: «… both or neither. Offline modules are built in App.Modules order: each one
finds the ones before it with OfflineDeps.Module.» Remove the `orm` import of `browser.go` if nothing else uses it.

`offline.go`, the `var (…)` block of errors gains:

```go
	ErrNoOfflineModule = errors.New("appkit: no offline module of that name is built yet — list it before the one that needs it in App.Modules, with Offline")
	ErrLocalScreensNeedOffline = errors.New("appkit: a module of Browser.Modules sets LocalScreens without Offline — give it Offline and Tables, or drop LocalScreens")
```

`offline.go`, `offlineModules`: first line inside the loop:

```go
		if m.LocalScreens && m.Offline == nil {
			return nil, nil, fmt.ErrType(fmt.Err(m.Name), ErrLocalScreensNeedOffline)
		}
```

and in the same loop the half check and the append become

```go
		if (m.Offline == nil) != (len(m.Tables)+len(m.Daily) == 0) {
			return nil, nil, fmt.ErrType(fmt.Err(m.Name), ErrOfflineHalf)
		}
		if m.Offline != nil {
			names = append(names, m.Name)
			tables = append(tables, m.Tables...)
			tables = append(tables, m.Daily...)
		}
```

`ErrOfflineHalf`'s text becomes «appkit: a module of Browser.Modules sets only one of Offline and Tables (or Daily) —
set both, or neither».

`offline.go`, `withDevice`: `cfg` gains, after `Tables: tables,`:

```go
			Daily:    dailyTables(b),
			Zone:     &d.Zone,
```

and append after `localScreens`:

```go
// dailyTables are the Daily tables of every offline module of b (D21).
func dailyTables(b Browser) []func() model.Model {
	var out []func() model.Model
	for _, m := range b.Modules {
		out = append(out, m.Daily...)
	}
	return out
}
```

(`d.Zone` is loaded before `withDevice` runs; `dbsync.Open` refuses Daily without a Zone.)

`offline.go`, `withDevice`: `split{device: c.Caller(), server: b.Caller, offline: names}` becomes
`split{device: c.Caller(), server: b.Caller, offline: localScreens(b)}`, and append after `buildOffline`:

```go
// localScreens are the modules whose screens use the device's copy (Module.LocalScreens, D26); every other operation
// goes to the server.
func localScreens(b Browser) []string {
	var names []string
	for _, m := range b.Modules {
		if m.LocalScreens {
			names = append(names, m.Name)
		}
	}
	return names
}
```

The comment of `type split` (or the line above it) says: «only the modules with LocalScreens go to the device».

`offline.go` imports `webtyp.com/country`; append after the `var` block:

```go
// OfflineDeps is what a module that works offline is built over on the device (D22): the device's database and ids,
// the tenant, the installation's zone and countries, and the offline modules built before it, in App.Modules order.
//
//	Offline: func(d browser.OfflineDeps) (crud.Module, error) { m, err := d.Module(agenda.Definition.Name); … }
type OfflineDeps struct {
	DB       *orm.DB
	IDs      model.IDGenerator
	TenantID  string          // App.TenantID
	Zone      time.Zone       // the installation's zone (App.Timezone)
	Countries country.Catalog // the installation's countries (App.Countries)

	built []builtOffline
}

type builtOffline struct {
	name string
	mod  crud.Module
}

// Module returns the offline module already built with that name (its Definition.Name), so one module gets what
// another provides without importing it; the caller asserts the type in one line.
func (d OfflineDeps) Module(name string) (crud.Module, error) {
	for _, b := range d.built {
		if b.name == name {
			return b.mod, nil
		}
	}
	return nil, fmt.ErrType(fmt.Err(name), ErrNoOfflineModule)
}
```

`offline.go`, `withDevice`: the `Modules` line of `cfg` becomes

```go
			Modules: func(db *orm.DB, ids model.IDGenerator) ([]crud.Module, error) {
				return buildOffline(app, b, OfflineDeps{DB: db, IDs: ids, TenantID: app.TenantID, Zone: d.Zone, Countries: app.Countries})
			},
```

`offline.go`, `buildOffline` is replaced by:

```go
// buildOffline builds every offline module of b over the device's database in App.Modules order: each one sees the
// ones built before it (D22).
func buildOffline(app appkit.App, b Browser, d OfflineDeps) ([]crud.Module, error) {
	var mods []crud.Module
	for _, def := range app.Modules {
		for _, m := range b.Modules {
			if m.Name != def.Name || m.Offline == nil {
				continue
			}
			mod, err := m.Offline(d)
			if err != nil {
				return nil, fmt.ErrType(fmt.Err(m.Name), err)
			}
			d.built = append(d.built, builtOffline{name: m.Name, mod: mod})
			mods = append(mods, mod)
		}
	}
	return mods, nil
}
```

## Stage 2 — tests

`tests/offline_test.go`, `TestOfflineBrowserModuleIsWhole`: `offline := func(browser.OfflineDeps) (crud.Module, error)
{ return fakeOps{}, nil }`; drop the `orm` import if unused; and, before `whole := …`:

```go
	screensOnly := browser.Module{Name: "fake", LocalScreens: true}
	app, b = browserKit(screensOnly)
	if _, err := newSession(app, b); !errors.Is(err, browser.ErrLocalScreensNeedOffline) {
		t.Fatalf("LocalScreens without Offline = %v, want ErrLocalScreensNeedOffline", err)
	}
```

(the first `app, b := browserKit(half)` stays `:=`).

New `browser/offline_deps_test.go` (`package browser`, no build tag):

```go
// Root-level test (justified): exercises buildOffline, split and localScreens — the device's modules and its caller are built inside withDevice, reached only
// after the server answers who is signed in and dbsync opens the browser database; natively nothing exported gets there.

package browser

import (
	"errors"
	"testing"

	"webtyp.com/appkit"
	"webtyp.com/crud"
	"webtyp.com/model"
	"webtyp.com/router"
)

type offlineMod struct{ name string }

func (m offlineMod) ModelName() string                  { return m.name }
func (m offlineMod) Definition() model.ModuleDefinition { return model.ModuleDefinition{Name: m.name} }
func (offlineMod) MountOperations(crud.Registry)        {}

// Offline modules are built in App.Modules order, whatever the order of Browser.Modules: each finds the ones before
// it and none after it (D22).
func TestOfflineModulesSeeTheOnesBuiltBefore(t *testing.T) {
	var agendaFromChart, chartFromAgenda error
	var got crud.Module
	app := appkit.App{Modules: []model.ModuleDefinition{{Name: "agenda"}, {Name: "chart"}}}
	b := Browser{Modules: []Module{
		{Name: "chart", Offline: func(d OfflineDeps) (crud.Module, error) {
			got, agendaFromChart = d.Module("agenda")
			return offlineMod{"chart"}, nil
		}},
		{Name: "agenda", Offline: func(d OfflineDeps) (crud.Module, error) {
			_, chartFromAgenda = d.Module("chart")
			return offlineMod{"agenda"}, nil
		}},
	}}
	mods, err := buildOffline(app, b, OfflineDeps{})
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 || mods[0].ModelName() != "agenda" || mods[1].ModelName() != "chart" {
		t.Fatalf("built %v, want agenda then chart", mods)
	}
	if agendaFromChart != nil || got.ModelName() != "agenda" {
		t.Fatalf("chart must find agenda: %v", agendaFromChart)
	}
	if !errors.Is(chartFromAgenda, ErrNoOfflineModule) {
		t.Fatalf("agenda asked for chart before it is built = %v, want ErrNoOfflineModule", chartFromAgenda)
	}
}
```

// caller is a connection the test tells apart by name.
type caller struct{ name string }

func (*caller) Call(router.Operation, model.Encodable, model.Decodable, func(error)) {}
func (*caller) Dispatch(router.Operation, model.Encodable)                          {}

// A module built on the device only to lend data keeps its screens on the server; LocalScreens sends them to the
// device (D26).
func TestOnlyLocalScreensUseTheDevice(t *testing.T) {
	lend := func(OfflineDeps) (crud.Module, error) { return offlineMod{"x"}, nil }
	b := Browser{Modules: []Module{
		{Name: "agenda", Offline: lend},
		{Name: "chart", Offline: lend, LocalScreens: true},
	}}
	device, server := &caller{"device"}, &caller{"server"}
	s := split{device: device, server: server, offline: localScreens(b)}
	if got := s.pick(router.Operation{Module: "agenda"}).(*caller).name; got != "server" {
		t.Fatalf("a module that only lends sent its screens to the %s", got)
	}
	if got := s.pick(router.Operation{Module: "chart"}).(*caller).name; got != "device" {
		t.Fatalf("a LocalScreens module sent its screens to the %s", got)
	}
}
```

`docs/TESTS.md`: the rows of the new tests. `README.md` and `docs/ARCHITECTURE.md`: where `Browser.Modules` / `Offline`
is described, `Offline func(d browser.OfflineDeps)`, built in App.Modules order, `d.Module(name)`, and `LocalScreens`
(zero value: the module only lends data; its screens use the server).

## Delivery check

```bash
gotest                                          # in appkit/ ✅ (TestOfflineModulesSeeTheOnesBuiltBefore, TestOnlyLocalScreensUseTheDevice)
grep -rn "Offline func(db" browser/              # → empty
grep -n "^//go:build" browser/offline_deps_test.go   # → empty
```
