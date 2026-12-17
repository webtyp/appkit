package browser

import (
	"errors"
	"sync"

	"webtyp.com/appkit"
	"webtyp.com/auth/me"
	"webtyp.com/country"
	"webtyp.com/crud"
	"webtyp.com/dbsync"
	"webtyp.com/dom"
	"webtyp.com/events"
	"webtyp.com/fmt"
	"webtyp.com/json"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/preferences"
	"webtyp.com/router"
	"webtyp.com/rpc"
	"webtyp.com/schedule"
	"webtyp.com/storage"
	"webtyp.com/time"
	"webtyp.com/view"
	"webtyp.com/webauthn"
)

var (
	ErrNoDevice                = errors.New("appkit: Browser.Device is nil — the browser main must give it appkit/frontend.Device{} (sign-in, second factor and offline modules need it)")
	ErrOfflineHalf             = errors.New("appkit: a module of Browser.Modules sets only one of Offline and Tables (or Daily) — set both, or neither")
	ErrNoOfflineModule         = errors.New("appkit: no offline module of that name is built yet — list it before the one that needs it in App.Modules, with Offline")
	ErrLocalScreensNeedOffline = errors.New("appkit: a module of Browser.Modules sets LocalScreens without Offline — give it Offline and Tables, or drop LocalScreens")
	ErrOfflineNeedsRPC         = errors.New("appkit: a module works offline but Browser.Caller is not an rpc caller — give it rpc.NewCaller(\"\")")
	errNoFiles                 = errors.New("appkit: this connection cannot send or fetch files")
)

// Device is what only a browser has (appkit/frontend.Device{}): the screen capabilities (WarnOnLeave, passkey
// ceremonies), the tab lock and storage request of dbsync, the server's change stream (Listen calls onMessage on every
// frame of path and reconnects on its own), and this device's delivery permit (D14): appkit renews it when a person
// signs in, forgets it when they sign out and signs every offline write with it.
type Device interface {
	view.Device            // WarnOnLeave: what a screen may use
	webauthn.PasskeyDevice // Passkeys: the browser's passkey ceremonies, asked by passkeyentry
	dbsync.TabLock
	dbsync.Persister
	Listen(path string, onMessage func())
	Notices(path string) events.Subscriber
	Renew(origin, userID, day string, done func(err error))
	Forget(userID string, done func(err error))
	Sign(userID, today, method, path, query, key string, body []byte, done func(header, value string, err error))
	// OpenLocal opens the database this device keeps for name, sealed with name's key (S2/D20). When name has no key —
	// never opened here, or destroyed — what an older key sealed under name is deleted first: nothing could read it.
	OpenLocal(name string, models ...model.Model) (storage.Conn, error)
	// DestroyLocal deletes name's database and then its key (crypto-shredding). Close every Conn of name first.
	DestroyLocal(name string) error
}

// What appkit keeps on this device (preferences.OfThisDevice).
// OfflineDeps is what a module that works offline is built over on the device (D22): the device's database and ids,
// the tenant, the installation's zone and countries, and the offline modules built before it, in App.Modules order.
//
//	Offline: func(d browser.OfflineDeps) (crud.Module, error) { m, err := d.Module(agenda.Definition.Name); … }
type OfflineDeps struct {
	DB        *orm.DB
	IDs       model.IDGenerator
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
		if m.LocalScreens && m.Offline == nil {
			return nil, nil, fmt.ErrType(fmt.Err(m.Name), ErrLocalScreensNeedOffline)
		}
		if (m.Offline == nil) != (len(m.Tables)+len(m.Daily) == 0) {
			return nil, nil, fmt.ErrType(fmt.Err(m.Name), ErrOfflineHalf)
		}
		if m.Offline != nil {
			names = append(names, m.Name)
			tables = append(tables, m.Tables...)
			tables = append(tables, m.Daily...)
		}
	}
	if len(names) == 0 {
		return nil, nil, nil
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
func withDevice(app appkit.App, b Browser, d *view.BrowserDeps, s *view.Session, shared *view.Records, userID string, names []string, tables []func() model.Model, newDay bool, next func(storage.Conn, error)) {
	if len(names) == 0 {
		next(nil, nil)
		return
	}
	go func() {
		localModels := dbsync.LocalModels(tables)
		if hasBrowserTasks(b) {
			localModels = append(localModels, &schedule.ScheduledTask{})
		}
		local, err := b.Device.OpenLocal(localName(app, userID), localModels...)
		if err != nil {
			next(nil, err)
			return
		}
		if newDay && deliverAndDestroyIfEmpty(app, b, local, userID) {
			local, err = b.Device.OpenLocal(localName(app, userID), localModels...)
			if err != nil {
				next(nil, err)
				return
			}
		}
		cfg := dbsync.ClientConfig{
			Origin: b.Caller.(*rpc.Caller).Origin(),
			Local:  local,
			Remote: b.Caller.(*rpc.Caller),
			Tables: tables,
			Daily:  dailyTables(b),
			Shown:  shownTables(b),
			Zone:   &d.Zone,
			Modules: func(db *orm.DB, ids model.IDGenerator) ([]crud.Module, error) {
				return buildOffline(app, b, OfflineDeps{DB: db, IDs: ids, TenantID: app.TenantID, Zone: d.Zone, Countries: app.Countries})
			},
			TenantID:  app.TenantID,
			UserID:    userID,
			Now:       time.NowNano,
			Records:   shared,
			Lock:      b.Device,
			Persister: b.Device,
			Signer:    permitSigner{permit: b.Device, userID: userID, zone: d.Zone},
		}
		// The files of the offline modules live in the device's database: a file saved without network is still
		// there after a reload, and leaves with the database at sign-out.
		crud.SetDefaultFiles(dbsync.DeviceFiles(local))
		c, err := dbsync.Open(cfg) // dbsync.ErrAnotherTab: the app is open in another tab of this browser (D17)
		if err != nil {
			next(nil, err)
			return
		}
		if err := addOfflinePerson(userID); err != nil {
			app.Log("appkit:", err)
		}
		b.Device.Listen(dbsync.EventsPath, c.Sync) // D17: the server says something changed → sync
		b.Device.WarnOnLeave(func() bool { return c.Status().Pending > 0 })
		s.Sync = deviceSync{c: c, local: local}
		if d.Notices != nil {
			d.Notices = syncedNotices{Subscriber: d.Notices, c: c}
		}
		d.Caller = shared.Caller(split{device: c.Caller(), server: b.Caller, offline: localScreens(b)})
		next(local, nil)
	}()
}

func hasBrowserTasks(b Browser) bool {
	for _, m := range b.Modules {
		if m.Tasks != nil {
			return true
		}
	}
	return false
}

func startBrowserSchedule(app appkit.App, b Browser, d view.BrowserDeps, local storage.Conn) (*schedule.Runner, storage.Conn, error) {
	var tasks []schedule.Task
	for _, m := range b.Modules {
		if m.Tasks == nil {
			continue
		}
		for _, t := range m.Tasks(d) {
			t.Name = m.Name + "." + t.Name
			tasks = append(tasks, t)
		}
	}
	if len(tasks) == 0 || b.Device == nil {
		return nil, nil, nil
	}
	var ownConn storage.Conn
	conn := local
	if conn == nil {
		var err error
		conn, err = b.Device.OpenLocal(app.Name+"-schedule", &schedule.ScheduledTask{})
		if err != nil {
			return nil, nil, err
		}
		ownConn = conn
	}
	r := &schedule.Runner{
		DB:    orm.New(conn),
		Zone:  d.Zone,
		Log:   app.Log,
		Lock:  b.Device,
		Tasks: tasks,
	}
	if err := r.Start(); err != nil {
		if ownConn != nil {
			if c, ok := ownConn.(interface{ Close() error }); ok {
				_ = c.Close()
			}
		}
		return nil, nil, err
	}
	return r, ownConn, nil
}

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

// dailyTables are the Daily tables of every offline module of b (D21).
func dailyTables(b Browser) []func() model.Model {
	var out []func() model.Model
	for _, m := range b.Modules {
		out = append(out, m.Daily...)
	}
	return out
}

// shownTables are the Tables and Daily tables of every module whose screens read this device's copy (D60).
func shownTables(b Browser) []func() model.Model {
	var out []func() model.Model
	for _, m := range b.Modules {
		if m.LocalScreens {
			out = append(out, m.Tables...)
			out = append(out, m.Daily...)
		}
	}
	return out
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

// signOut ends the session: the device forgets the day this person may open offline (D5), their key (nothing new
// is signed in their name; what they wrote is still delivered, D14), closes this person's device client, so only the
// next open delivers what they left queued (D14), and destroys their local encryption sealer when nothing is left
// queued on this device (S2/D20), then the server ends the session.
func signOut(app appkit.App, b Browser, userID string, device deviceSync) {
	if err := signedInToday.Forget(); err != nil {
		app.Log("appkit:", err)
	}
	finish := func() {
		if err := preferences.ForgetPerson(); err != nil { // the next person sees the app's defaults
			app.Log("appkit:", err)
		}
		me.SignOut(func() {
			dom.Navigate("")
		})
	}
	if b.Device == nil || userID == "" {
		finish()
		return
	}
	pending := 0 // no device client: nothing of theirs is queued in this tab
	if device.c != nil {
		if err := device.c.Close(); err != nil { // it waits for a sync in flight; nothing leaves it afterwards
			app.Log("appkit:", err)
		}
		pending = device.c.Status().Pending
	}
	if pending == 0 {
		if c, ok := device.local.(interface{ Close() error }); ok {
			_ = c.Close()
		}
		destroyLocal(app, b, userID)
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

var (
	offlineMu        sync.Mutex
	memOfflinePeople []string
)

func offlinePeopleList() []string {
	v, ok := offlinePeople.Get()
	if ok {
		if v == "" {
			return nil
		}
		return fmt.Convert(v).Split(listSeparator)
	}
	offlineMu.Lock()
	defer offlineMu.Unlock()
	return append([]string(nil), memOfflinePeople...)
}

func isOfflinePerson(userID string) bool {
	for _, p := range offlinePeopleList() {
		if p == userID {
			return true
		}
	}
	return false
}

func addOfflinePerson(userID string) error {
	if isOfflinePerson(userID) {
		return nil
	}
	next := append(offlinePeopleList(), userID)
	offlineMu.Lock()
	memOfflinePeople = next
	offlineMu.Unlock()
	return offlinePeople.Set(fmt.JoinSlice(next, listSeparator))
}

func removeOfflinePerson(userID string) error {
	people := offlinePeopleList()
	var kept []string
	for _, p := range people {
		if p != userID {
			kept = append(kept, p)
		}
	}
	if len(kept) == len(people) {
		return nil
	}
	offlineMu.Lock()
	memOfflinePeople = kept
	offlineMu.Unlock()
	return offlinePeople.Set(fmt.JoinSlice(kept, listSeparator))
}

func destroyLocal(app appkit.App, b Browser, userID string) {
	if err := b.Device.DestroyLocal(localName(app, userID)); err != nil {
		app.Log("appkit:", err)
	}
	if err := removeOfflinePerson(userID); err != nil {
		app.Log("appkit:", err)
	}
}

func deliverAndDestroyIfEmpty(app appkit.App, b Browser, local storage.Conn, userID string) bool {
	pending, err := dbsync.Deliver(local, b.Caller.(*rpc.Caller), time.NowNano)
	if err != nil {
		app.Log("appkit:", err)
		return false
	}
	if pending != 0 {
		return false
	}
	if c, ok := local.(interface{ Close() error }); ok {
		_ = c.Close()
	}
	destroyLocal(app, b, userID)
	return true
}

// deliverOthers sends what the other people of this device left queued, signed by them, whoever is signed in now
// or nobody (D14). It runs in its own goroutine and logs what fails: the next open tries again.
func deliverOthers(app appkit.App, b Browser, tables []func() model.Model, except string) {
	go func() {
		for _, userID := range offlinePeopleList() {
			if userID == except {
				continue
			}
			local, err := b.Device.OpenLocal(localName(app, userID), dbsync.LocalModels(tables)...)
			if err != nil {
				app.Log("appkit:", err)
				continue
			}
			if !deliverAndDestroyIfEmpty(app, b, local, userID) {
				if c, ok := local.(interface{ Close() error }); ok {
					_ = c.Close()
				}
			}
		}
	}()
}

// syncedNotices hands each server notice to the screens once this device's copy has caught up with the server
// (dbsync.Client.SyncThen): a screen of an offline module reads its device, which has the change only after a sync,
// so a notice read at once would read the copy from before it (a booking the doctor's agenda never shows).
type syncedNotices struct {
	events.Subscriber
	c *dbsync.Client
}

func (n syncedNotices) Subscribe(topic string, h events.Handler) events.Subscription {
	return n.Subscriber.Subscribe(topic, func(ev events.Event) { n.c.SyncThen(func() { h(ev) }) })
}

// split sends only the modules with LocalScreens to the device and every other one to the server. It passes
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

// deviceSync is the device's dbsync client as the layout reads it (view.Sync, D6).
type deviceSync struct {
	c     *dbsync.Client
	local storage.Conn
}

func (s deviceSync) Status() view.SyncStatus { return syncStatus(s.c.Status()) }

func (s deviceSync) OnStatus(fn func(view.SyncStatus)) {
	s.c.OnStatus(func(st dbsync.Status) { fn(syncStatus(st)) })
}

func (s deviceSync) Refused() ([]view.RefusedWrite, error) {
	refused, err := s.c.Rejected()
	if err != nil {
		return nil, err
	}
	out := make([]view.RefusedWrite, 0, len(refused))
	for _, m := range refused {
		out = append(out, view.RefusedWrite{ID: m.Id, Op: m.Op, Reason: m.Reason, At: m.CreatedAt})
	}
	return out, nil
}

func (s deviceSync) Dismiss(id string) error { return s.c.Dismiss(id) }

func syncStatus(st dbsync.Status) view.SyncStatus {
	return view.SyncStatus{Online: st.Online, Pending: st.Pending, Refused: st.Rejected, LastSync: st.LastSync, Persisted: st.Persisted}
}

var _ view.Sync = deviceSync{}
