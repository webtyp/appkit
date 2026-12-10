---
PLAN: "feat: modules that work offline — rules on the server, the device database in the browser, offline start, delivery permit, live sync"
EXECUTOR: local
REVIEWER: none
---

> Read AGENTS.md at the repo root before any change.
> **Local execution:** when the delivery check passes, mark it 🟢 local in the master's F2b row and stop. Never push,
> tag or publish (skill `master-plan` «Local execution»).

# appkit — offline modules (offline-first F2b, part 3 of 3)

Master: `veltylabs/mjosefa-cms/docs/OFFLINE_FIRST_MASTER_PLAN.md` (D1, D2, D5, D14, D17). Runs after F2a·0
(`router/docs/PLAN_ANONYMOUS_401.md`), F2a (`rpc`, `auth`, `dbsync` `PLAN_DELIVERY_PERMIT.md`) and F2b parts 1–2
(`appkitc/docs/PLAN_OFFLINE_TABLES.md`, `dbsync/docs/PLAN_DEVICE_DELIVERY.md`).

`appkit` has local work of other waves (`Browser.Letterhead`, `replace webtyp.com/document`, error texts in
`app.go`/`backend/`): keep it. If `docs/PLAN_SIDES.md` already ran, the package `browser` has a new name: apply the
browser stages to it, same files and code.

## Why

- **D1** Each module decides whether it works offline: the server learns which tables devices keep and which rows each
  person receives (`dbsync.Rule`), the browser learns how to run the module on the device. The app only lists modules.
- **D2** The app chooses the browser database (`indexdb.New`) and gives it to `appkit`; one database per person on the
  device (`<TenantID>-<user id>`).
- **D5** The app opens with no server if that person signed in on that device that same day.
- **D14** When a person signs in the device renews their permit; when they sign out it forgets the key; every offline
  write is signed; opening the app sends what other people of the device left queued, signed by them.
- **D17** One tab owns the device (`dbsync.Open` → `ErrAnotherTab`); the server's change notices make the device sync.
- Every app answers a repeated write once (`idempotency`): a write queued offline may arrive twice.

## Tools

```bash
go install webtyp.com/devflow/cmd/gotest@latest
go install webtyp.com/lang/cmd/langc@latest
export PATH="$PATH:$(go env GOPATH)/bin"
```

Environment: `GOPRIVATE=webtyp.com/*,github.com/veltylabs/*`, `GOFLAGS=-mod=mod`. `go.mod` gains (local wave, skill
`codejob` «gopush and local `replace`»): `replace webtyp.com/auth => ../auth`, `webtyp.com/dbsync => ../dbsync`,
`webtyp.com/rpc => ../rpc`, `webtyp.com/router => ../router`; then `go get webtyp.com/dbsync webtyp.com/idempotency
webtyp.com/changelog && go mod tidy`.

## Ecosystem search

- `dbsync.Rule`, `NewServer`, `Open`, `Deliver`, `EventsPath`, `LocalModels`, `ClientConfig.Signer` — **reuse**.
- `changelog.New(TxConn, ...NewModel)` wraps the database so every write of a tracked table is logged — **reuse**.
- `idempotency.New(db, now).Middleware()` — **reuse**; `Purge(before)` keeps the table small.
- `preferences.OfThisDevice(name)` keeps a value on this device (localStorage) — **reuse** for D5 and the people list.
- `auth/devicepermit/frontend` (F2a), `dbsync/frontend` (`TabLock`, `Persister`, F2b part 2) and `sse` (the change
  stream) — **reuse**, bundled in a new `appkit/frontend.Device` that the app passes as `Browser.Device`. `appkit/browser`
  takes an interface and never imports `syscall/js`; no file carries a `wasm`/`!wasm` tag (skill `project-layout`
  «Sides»).
- `view.Records.Caller` and `view/caller_lister.go:189,219`: screens reach file upload through the wrapped caller
  (`router.FileSender` / `router.FileFetcher`): the caller that splits device and server implements both.

## Design gate

1. **Prior art:** `backend.Module.DefaultGrants` (a module declares, `appkit` collects); `Browser.DocumentEngines`
   (the app injects a browser capability).
2. **Novice-name test:** `backend.Module.Offline`, `browser.Module.Offline` + `Tables`, `Browser.Local`,
   `Browser.Device`, `browser.Device`, `appkit/frontend.Device`.
3. **Complexity ledger:** backend +1 field, +1 error, +1 `Built` field; browser +2 `Browser` fields, +2 `Module`
   fields, +1 interface, +4 errors, 1 new file `offline.go`; new package `appkit/frontend` (1 type).
4. **Where it belongs:** `appkit` composes; the sync is `dbsync`'s, the permit `auth`'s.
5. **What it deletes:** nothing.

## Stage 1 — backend (apply exactly)

`backend/backend.go`, in `type Module struct`, after `DefaultGrants`:

```go
	// Offline declares the tables of this module that devices keep and which rows each person receives (D1,
	// dbsync.Rule). nil = the module works only online. d is what Build receives before any module is built: a
	// Scope reads with d.DB.
	Offline func(d Deps) ([]dbsync.Rule, error)
```

and in the error `var` block:

```go
	ErrNoChangeLog     = fmt.Err("appkit: a module works offline but the database cannot log changes in a transaction (changelog.TxConn)")
```

`backend/build.go`, in `type Built struct`, after `api`:

```go
	idem *idempotency.Store // answers a repeated write once (Idempotency-Key); nil without a database
```

In `Build`, right after `warnLeftovers(conn, schema, app.Log)`:

```go
	rules, err := offlineRules(app, b, d)
	if err != nil {
		return nil, err
	}
	var changes *changelog.Log
	if len(rules) > 0 {
		if changes, err = logChanges(conn, rules); err != nil {
			return nil, err
		}
		d.DB = orm.New(changes) // every write of an offline table is logged: devices pull it
	}
	if out.idem, err = idempotency.New(d.DB, time.NowNano); err != nil {
		return nil, err
	}
	if _, err := out.idem.Purge(time.NowNano() - idempotencyKeep); err != nil {
		return nil, err
	}
```

In `Build`, right after the `out.entry(&d, b, s, &ops)` block (`out.Authorize` is known there):

```go
	if len(rules) > 0 {
		devices, err := dbsync.NewServer(dbsync.ServerConfig{DB: d.DB, Log: changes, Rules: rules, Authorize: out.Authorize, Now: time.NowNano})
		if err != nil {
			return nil, err
		}
		out.api = append(out.api, devices) // /api/dbsync/… and the change notices (D17)
	}
```

New functions at the end of `backend/build.go`:

```go
// idempotencyKeep is how long a write's answer is kept to answer it again: longer than a delivery permit lives
// (devicepermit.DefaultDays), so a write signed offline and sent twice is applied once.
var idempotencyKeep = (8 * 24 * 60 * time.Minute).Nano()

// offlineRules are the dbsync rules of every module of App.Modules that works offline, in App.Modules order.
func offlineRules(app appkit.App, b Backend, d Deps) ([]dbsync.Rule, error) {
	var rules []dbsync.Rule
	for _, def := range app.Modules {
		part, _ := partOf(b, def.Name)
		if part.Offline == nil {
			continue
		}
		r, err := part.Offline(d)
		if err != nil {
			return nil, fmt.ErrType(fmt.Err(def.Name), err)
		}
		rules = append(rules, r...)
	}
	return rules, nil
}

// logChanges wraps conn in a change log of the offline tables.
func logChanges(conn storage.Conn, rules []dbsync.Rule) (*changelog.Log, error) {
	txc, ok := conn.(changelog.TxConn)
	if !ok {
		return nil, ErrNoChangeLog
	}
	tracked := make([]changelog.NewModel, len(rules))
	for i, r := range rules {
		tracked[i] = r.Model
	}
	return changelog.New(txc, tracked...)
}
```

In `Mount`, first line after `b := out.backend`:

```go
	if out.idem != nil {
		r.Use(out.idem.Middleware()) // before any route: a repeated write is answered once
	}
```

Imports of `build.go` gain `webtyp.com/changelog`, `webtyp.com/dbsync`, `webtyp.com/idempotency` (`storage` and
`orm` are already there; `time` is `webtyp.com/time`). `backend.go` gains `webtyp.com/dbsync`.

## Stage 2 — browser (apply exactly)

`browser/browser.go`, in `type Browser struct`, after `Letterhead`:

```go
	Local  func(name string, models ...model.Model) (storage.Conn, error) // D2: the browser database (indexdb.New); required when a module works offline
	Device Device                                                       // what only a browser has (appkit/frontend.Device{}): tab lock, storage request, change stream, delivery permit (D14, D17); required when a module works offline
```

`type Module struct` becomes:

```go
// Module is the screens of one module. Name is the module's Definition.Name; Screens nil = a module with no screen.
// A module that works offline (D1) also gives Offline, the module built over the device's database, and Tables, the
// same factories as its server rules (dbsync.Rule.Model); both or neither.
type Module struct {
	Name    string
	Screens func(d view.BrowserDeps) []view.Screen
	Offline func(db *orm.DB, ids model.IDGenerator) (crud.Module, error)
	Tables  []func() model.Model
}
```

`NewSession` becomes (the changes: `shared`, `offlineModules`, `signOut`, the offline start, `withDevice`,
`deliverOthers`, `rememberToday`, the permit):

```go
func NewSession(app appkit.App, b Browser, done func(view.Session, error)) {
	d, err := browserDeps(app, b)
	if err != nil {
		done(view.Session{}, err)
		return
	}
	names, tables, err := offlineModules(b)
	if err != nil {
		done(view.Session{}, err)
		return
	}

	applyLanguage(app.Log)
	shared := view.NewRecords() // one page of records: what one saves the others see
	d.Caller = shared.Caller(b.Caller)
	s := view.Session{Name: app.Name, Caller: b.Caller, Zone: d.Zone, Log: app.Log}
	if len(app.SignIn) == 0 {
		s.Screens, err = Screens(app, b, d)
		done(s, err)
		return
	}
	signedIn := "" // who is signed in, once known: signing out forgets their key and their day
	s.SignOut = func() { signOut(app, b, signedIn) }
	s.IdleSeconds = sessionIdleSeconds
	enter := func(who me.Me) { // the screens of a signed-in person, on the device when modules work offline
		signedIn = who.Id
		s.User = view.User{ID: who.Id, Name: who.Name, Avatar: who.Avatar, Grants: who.GrantList()}
		d.Can = s.User.Can // the screens offer only what this person may do, with the server's rule
	}
	me.Read(b.Caller, func(who me.Me, ok bool, err error) {
		switch {
		case err != nil: // no server: open offline if this person signed in here today (D5)
			s.ServerDown = true
			if earlier, ok := signedInEarlierToday(d.Zone); ok && len(names) > 0 {
				enter(earlier)
				withDevice(app, b, &d, shared, earlier.Id, names, tables, func(err error) {
					if err != nil {
						done(s, err)
						return
					}
					s.Screens, err = Screens(app, b, d)
					done(s, err)
				})
				return
			}
			s.Screens, err = Screens(app, b, d)
			done(s, err)
			return
		case ok:
			enter(who)
			if err := rememberToday(d.Zone, who); err != nil {
				app.Log("appkit:", err)
			}
			if len(names) > 0 {
				deliverOthers(app, b, tables, who.Id)
			}
			renewPermit(app, b, who.Id, d.Zone, len(names) > 0, func() {
				loadPreferences(app, b.Caller, who.Id, func() {
					d.Notices = connectNotices() // only a signed-in user has notices: the screens are built after, with them
					s.Notices = d.Notices
					withDevice(app, b, &d, shared, who.Id, names, tables, func(err error) {
						if err != nil {
							done(s, err)
							return
						}
						s.Screens, err = Screens(app, b, d)
						done(s, err)
					})
				})
			})
			return
		}
		if err := signedInToday.Forget(); err != nil { // nobody is signed in: nobody opens offline today
			app.Log("appkit:", err)
		}
		if len(names) > 0 {
			deliverOthers(app, b, tables, "")
		}
		s.Screens, err = Screens(app, b, d)
		if err != nil {
			done(s, err)
			return
		}
		addEntries(s, d, b.SignIn, done)
	})
}
```

Delete the old body of `s.SignOut` (it moves to `signOut`). Imports of `browser.go` gain `webtyp.com/crud`,
`webtyp.com/orm`, `webtyp.com/storage`.

New `browser/offline.go`:

```go
package browser

import (
	"errors"

	"webtyp.com/appkit"
	"webtyp.com/auth/me"
	"webtyp.com/crud"
	"webtyp.com/dbsync"
	"webtyp.com/dom"
	"webtyp.com/fmt"
	"webtyp.com/json"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/preferences"
	"webtyp.com/router"
	"webtyp.com/rpc"
	"webtyp.com/time"
	"webtyp.com/view"
)

var (
	ErrNoLocal         = errors.New("appkit: a module works offline but Browser.Local is nil — give it the browser database (indexdb.New)")
	ErrNoDevice        = errors.New("appkit: a module works offline but Browser.Device is nil — give it appkit/frontend.Device{}")
	ErrOfflineHalf     = errors.New("appkit: a module of Browser.Modules sets only one of Offline and Tables — set both, or neither")
	ErrOfflineNeedsRPC = errors.New("appkit: a module works offline but Browser.Caller is not an rpc caller — give it rpc.NewCaller(\"\")")
	errNoFiles         = errors.New("appkit: this connection cannot send or fetch files")
)

// Device is what only a browser has (appkit/frontend.Device{}): the tab lock and the storage request of dbsync, the
// server's change stream (Listen calls onMessage on every frame of path and reconnects on its own), and this device's
// delivery permit (D14): appkit renews it when a person signs in, forgets it when they sign out and signs every offline
// write with it.
type Device interface {
	dbsync.TabLock
	dbsync.Persister
	Listen(path string, onMessage func())
	Renew(origin, userID, day string, done func(err error))
	Forget(userID string, done func(err error))
	Sign(userID, today, method, path, query, key string, body []byte, done func(header, value string, err error))
}

// What appkit keeps on this device (preferences.OfThisDevice).
var (
	signedInToday = preferences.OfThisDevice("signed_in_today") // "<date> <who as JSON>": who may open offline today (D5)
	offlinePeople = preferences.OfThisDevice("offline_people")  // the people with a database on this device (D14)
)

const (
	fieldSeparator = " "
	listSeparator  = ","
	nameSeparator  = "-"
)

// offlineModules are the names of the modules of b that work offline and all their tables.
func offlineModules(b Browser) (names []string, tables []func() model.Model, err error) {
	for _, m := range b.Modules {
		if (m.Offline == nil) != (len(m.Tables) == 0) {
			return nil, nil, fmt.ErrType(fmt.Err(m.Name), ErrOfflineHalf)
		}
		if m.Offline != nil {
			names = append(names, m.Name)
			tables = append(tables, m.Tables...)
		}
	}
	if len(names) == 0 {
		return nil, nil, nil
	}
	if b.Local == nil {
		return nil, nil, ErrNoLocal
	}
	if b.Device == nil {
		return nil, nil, ErrNoDevice
	}
	if _, ok := b.Caller.(*rpc.Caller); !ok {
		return nil, nil, ErrOfflineNeedsRPC
	}
	return names, tables, nil
}

// localName is userID's database on this device (D2).
func localName(app appkit.App, userID string) string { return app.TenantID + nameSeparator + userID }

func today(z time.Zone) string { return z.Date(time.NowUnix()) }

// withDevice opens userID's database when the app has offline modules, makes d.Caller send their operations there
// and the rest to the server, and calls next. dbsync.Open blocks: it runs in its own goroutine, and next runs there.
func withDevice(app appkit.App, b Browser, d *view.BrowserDeps, shared *view.Records, userID string, names []string, tables []func() model.Model, next func(error)) {
	if len(names) == 0 {
		next(nil)
		return
	}
	go func() {
		local, err := b.Local(localName(app, userID), dbsync.LocalModels(tables)...)
		if err != nil {
			next(err)
			return
		}
		cfg := dbsync.ClientConfig{
			Local:    local,
			Remote:   b.Caller.(*rpc.Caller),
			Tables:   tables,
			Modules:  func(db *orm.DB, ids model.IDGenerator) ([]crud.Module, error) { return buildOffline(b, db, ids) },
			TenantID: app.TenantID,
			UserID:   userID,
			Now:      time.NowNano,
			Records:  shared,
			Lock:      b.Device,
			Persister: b.Device,
			Signer:    permitSigner{permit: b.Device, userID: userID, zone: d.Zone},
		}
		c, err := dbsync.Open(cfg) // dbsync.ErrAnotherTab: the app is open in another tab of this browser (D17)
		if err != nil {
			next(err)
			return
		}
		if err := addOfflinePerson(userID); err != nil {
			app.Log("appkit:", err)
		}
		b.Device.Listen(dbsync.EventsPath, c.Sync) // D17: the server says something changed → sync
		d.Caller = shared.Caller(split{device: c.Caller(), server: b.Caller, offline: names})
		next(nil)
	}()
}

// buildOffline builds every offline module of b over the device's database.
func buildOffline(b Browser, db *orm.DB, ids model.IDGenerator) ([]crud.Module, error) {
	var mods []crud.Module
	for _, m := range b.Modules {
		if m.Offline == nil {
			continue
		}
		mod, err := m.Offline(db, ids)
		if err != nil {
			return nil, fmt.ErrType(fmt.Err(m.Name), err)
		}
		mods = append(mods, mod)
	}
	return mods, nil
}

// renewPermit renews the signed-in person's permit before the device opens, so their first write is signed, then
// calls next. A failure is logged: the writes still go with the session.
func renewPermit(app appkit.App, b Browser, userID string, zone time.Zone, offline bool, next func()) {
	if !offline {
		next()
		return
	}
	b.Device.Renew("", userID, today(zone), func(err error) {
		if err != nil {
			app.Log("appkit:", err)
		}
		next()
	})
}

// permitSigner signs with userID's permit, dated by the installation's zone when each write is written.
type permitSigner struct {
	permit Device
	userID string
	zone   time.Zone
}

func (s permitSigner) Sign(method, path, query, key string, body []byte, done func(header, value string, err error)) {
	s.permit.Sign(s.userID, today(s.zone), method, path, query, key, body, done)
}

// signOut ends the session: the device forgets the day this person may open offline (D5) and their key (nothing new
// is signed in their name; what they wrote is still delivered, D14), then the server ends the session.
func signOut(app appkit.App, b Browser, userID string) {
	if err := signedInToday.Forget(); err != nil {
		app.Log("appkit:", err)
	}
	finish := func() {
		me.SignOut(func() {
			if err := preferences.ForgetPerson(); err != nil { // the next person sees the app's defaults
				app.Log("appkit:", err)
			}
			dom.Navigate("")
		})
	}
	if b.Device == nil || userID == "" {
		finish()
		return
	}
	b.Device.Forget(userID, func(err error) {
		if err != nil {
			app.Log("appkit:", err)
		}
		finish()
	})
}

// rememberToday keeps who signed in, so the app opens with no server later today (D5).
func rememberToday(zone time.Zone, who me.Me) error {
	var body []byte
	if err := json.Encode(&who, &body); err != nil {
		return err
	}
	return signedInToday.Set(today(zone) + fieldSeparator + string(body))
}

// signedInEarlierToday is who signed in on this device today and has not signed out.
func signedInEarlierToday(zone time.Zone) (me.Me, bool) {
	v, ok := signedInToday.Get()
	day := today(zone) + fieldSeparator
	if !ok || !fmt.HasPrefix(v, day) {
		return me.Me{}, false
	}
	who := me.Me{}
	if err := json.Decode([]byte(v[len(day):]), &who); err != nil {
		return me.Me{}, false
	}
	return who, who.Id != ""
}

func offlinePeopleList() []string {
	v, ok := offlinePeople.Get()
	if !ok || v == "" {
		return nil
	}
	return fmt.Convert(v).Split(listSeparator)
}

func addOfflinePerson(userID string) error {
	people := offlinePeopleList()
	for _, p := range people {
		if p == userID {
			return nil
		}
	}
	return offlinePeople.Set(fmt.JoinSlice(append(people, userID), listSeparator))
}

// deliverOthers sends what the other people of this device left queued, signed by them, whoever is signed in now
// or nobody (D14). It runs in its own goroutine and logs what fails: the next open tries again.
func deliverOthers(app appkit.App, b Browser, tables []func() model.Model, except string) {
	go func() {
		for _, userID := range offlinePeopleList() {
			if userID == except {
				continue
			}
			local, err := b.Local(localName(app, userID), dbsync.LocalModels(tables)...)
			if err != nil {
				app.Log("appkit:", err)
				continue
			}
			if _, err := dbsync.Deliver(local, b.Caller.(*rpc.Caller), time.NowNano); err != nil {
				app.Log("appkit:", err)
			}
		}
	}()
}

// split sends the operations of the offline modules to the device and every other one to the server. It passes
// files on, so screens that upload or show files work on both (view/caller_lister.go).
type split struct {
	device  router.Caller
	server  router.Caller
	offline []string // module names
}

func (s split) pick(op router.Operation) router.Caller {
	for _, m := range s.offline {
		if m == op.Module {
			return s.device
		}
	}
	return s.server
}

func (s split) Call(op router.Operation, args model.Encodable, into model.Decodable, done func(err error)) {
	s.pick(op).Call(op, args, into, done)
}

func (s split) Dispatch(op router.Operation, args model.Encodable) { s.pick(op).Dispatch(op, args) }

func (s split) SendFile(op router.Operation, fields model.Encodable, file []byte, into model.Decodable, done func(err error)) {
	f, ok := s.pick(op).(router.FileSender)
	if !ok {
		done(errNoFiles)
		return
	}
	f.SendFile(op, fields, file, into, done)
}

func (s split) FetchFile(op router.Operation, id string, done func(file []byte, mime string, err error)) {
	f, ok := s.pick(op).(router.FileFetcher)
	if !ok {
		done(nil, "", errNoFiles)
		return
	}
	f.FetchFile(op, id, done)
}

var (
	_ router.FileSender  = split{}
	_ router.FileFetcher = split{}
)
```

New `frontend/device.go` (no build tag: `frontend/` is browser-only by its folder; it is the only appkit package that
imports `auth/devicepermit/frontend`, `dbsync/frontend` and the `sse` client):

```go
// Package frontend is what only a browser gives appkit: the app passes Device{} as browser.Browser.Device.
package frontend

import (
	"webtyp.com/appkit/browser"
	permit "webtyp.com/auth/devicepermit/frontend"
	sync "webtyp.com/dbsync/frontend"
	"webtyp.com/sse"
)

// Device is the browser's tab lock, storage request, change stream and delivery permit.
type Device struct {
	sync.TabLock
	sync.Persister
}

var _ browser.Device = Device{}

// Listen calls onMessage on every frame the server sends on path; it reconnects on its own.
func (Device) Listen(path string, onMessage func()) {
	stream := sse.New(&sse.Config{}).Client(&sse.ClientConfig{Endpoint: path, RetryInterval: 1000, MaxRetryDelay: 30000})
	stream.OnMessage(func(*sse.SSEMessage) { onMessage() })
	stream.Connect()
}

// Renew is devicepermit's Renew.
func (Device) Renew(origin, userID, day string, done func(err error)) { permit.Renew(origin, userID, day, done) }

// Forget is devicepermit's Forget.
func (Device) Forget(userID string, done func(err error)) { permit.Forget(userID, done) }

// Sign signs one request with userID's key, dated today (the installation's date now).
func (Device) Sign(userID, today, method, path, query, key string, body []byte, done func(header, value string, err error)) {
	permit.Signer{UserID: userID, Today: func() string { return today }}.Sign(method, path, query, key, body, done)
}
```

If `docs/PLAN_SIDES.md` already created `frontend/`, add this file to it; the package name stays `frontend`.

## Stage 3 — tests

`tests/offline_test.go` (native; the offline start, the device and the permit run in the browser: they are walked end
to end by the stories H-SYNC-01 and H-ENCOUNTER-10 of F4):

```go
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
	"webtyp.com/orm"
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
	offline := func(*orm.DB, model.IDGenerator) (crud.Module, error) { return fakeOps{}, nil }
	half := browser.Module{Name: "fake", Offline: offline}
	app, b := browserKit(half)
	if _, err := newSession(app, b); !errors.Is(err, browser.ErrOfflineHalf) {
		t.Fatalf("Offline without Tables = %v, want ErrOfflineHalf", err)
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
```

Rows at the end of `docs/TESTS.md`:

```markdown
| [TestOfflineModuleIsServedToDevices](../tests/offline_test.go) | a module with offline rules is served to devices |
| [TestOfflineNeedsADatabaseThatLogsChanges](../tests/offline_test.go) | offline rules on a database without transactions refuse to start |
| [TestRepeatedWriteRunsOnce](../tests/offline_test.go) | a write sent twice with one key runs once |
| [TestOfflineBrowserModuleIsWhole](../tests/offline_test.go) | an offline browser module gives Offline and Tables, and the app a database and a device |
```

## Stage 4 — translations

`langc sync .`, then fill every empty value it reports (`ErrNoChangeLog`, `ErrNoLocal`, `ErrNoDevice`, `ErrOfflineHalf`,
`ErrOfflineNeedsRPC`, `errNoFiles`). Zero untranslated, zero reuse warnings.

## Stage 5 — documentation

- `README.md`, «Step-by-Step Guide»: one step «A module that works offline», with the three lines an app and a
  module write:

  ```go
  // the module's backend part (config/services)
  backend.Module{Name: encounter.Definition.Name, Build: encounter.Build, Offline: encounter.OfflineRules}
  // the module's browser part (screens)
  browser.Module{Name: encounter.Definition.Name, Screens: encounterui.Screens, Offline: encounter.BuildOffline, Tables: encounter.OfflineTables}
  // web/browser/main.go: the database and the permit
  browser.Browser{…, Local: indexdb.New, Device: frontend.Device{}}   // frontend = webtyp.com/appkit/frontend
  ```

  and `devicepermit.Mode{}` in `App.SignIn`.
- `docs/ARCHITECTURE.md`: one section «Offline modules» — the server wraps the database in a change log of the
  offline tables and serves `dbsync`; every app answers a repeated write once; the browser opens one database per
  person, splits operations between device and server, opens offline the same day, renews and forgets the permit,
  and delivers the other people's queues on open.

## Delivery check

```bash
gotest   # in appkit/ ✅ (frontend/ is vetted for the browser)
langc sync .   # 0 untranslated, 0 reuse warnings
grep -rn "syscall/js" browser/browser.go browser/offline.go   # → empty
grep -rln "^//go:build" frontend/ browser/offline.go tests/offline_test.go   # → empty: the folder picks the side
```
