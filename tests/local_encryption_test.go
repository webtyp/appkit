package tests

import (
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"webtyp.com/appkit"
	"webtyp.com/appkit/browser"
	"webtyp.com/auth"
	"webtyp.com/auth/me"
	"webtyp.com/changelog"
	"webtyp.com/columncipher"
	"webtyp.com/crud"
	"webtyp.com/dbsync"
	"webtyp.com/events"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/preferences"
	"webtyp.com/router"
	"webtyp.com/router/backend/mock"
	"webtyp.com/router/backend/routertest"
	"webtyp.com/rpc"
	"webtyp.com/storage"
	"webtyp.com/storage/mem"
	wtime "webtyp.com/time"
	"webtyp.com/unixid"
	"webtyp.com/view"
	"webtyp.com/webauthn"
)

type secretNote struct {
	Id   string
	Body string
}

var secretNoteSchema = []model.Field{
	{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}},
	{Name: "body", Type: model.Text(), DB: &model.FieldDB{EncryptedOnDevice: true}},
}

func (n *secretNote) ModelName() string     { return "secret_note" }
func (n *secretNote) Allow() model.Action   { return model.Create | model.Read }
func (n *secretNote) Schema() []model.Field { return secretNoteSchema }
func (n *secretNote) Pointers() []any       { return []any{&n.Id, &n.Body} }
func (n *secretNote) IsNil() bool           { return n == nil }
func (n *secretNote) Item() model.Item      { return model.Item{ID: n.Id, Label: n.Body} }
func (n *secretNote) EncodeFields(w model.FieldWriter) {
	w.String("id", n.Id)
	w.String("body", n.Body)
}
func (n *secretNote) DecodeFields(r model.FieldReader) {
	if v, ok := r.String("id"); ok {
		n.Id = v
	}
	if v, ok := r.String("body"); ok {
		n.Body = v
	}
}

type secretNoteList []*secretNote

func (l *secretNoteList) Append() model.Fielder {
	m := &secretNote{}
	*l = append(*l, m)
	return m
}
func (l *secretNoteList) At(i int) model.Fielder           { return (*l)[i] }
func (l *secretNoteList) Len() int                         { return len(*l) }
func (l *secretNoteList) IsNil() bool                      { return l == nil }
func (l *secretNoteList) EncodeFields(w model.FieldWriter) {}
func (l *secretNoteList) DecodeFields(r model.FieldReader) {}

type encTestIDs struct{ n atomic.Int64 }

func (g *encTestIDs) NewID() string { return "srv-" + strconv.FormatInt(g.n.Add(1), 10) }

type secretNoteModule struct {
	db  *orm.DB
	ids model.IDGenerator
}

func (m secretNoteModule) ModelName() string { return "notes" }
func (m secretNoteModule) Definition() model.ModuleDefinition {
	return model.ModuleDefinition{
		Name:     "notes",
		Entities: []model.Definition{{
			Name:  "secret_note",
			Allow: model.Create | model.Read,
			Rules: model.Rules{Create: model.HaveNoBusinessRule, Read: model.HaveNoBusinessRule},
		}},
	}
}
func (m secretNoteModule) MountOperations(reg crud.Registry) {
	reg.AddStoredEntity(crud.StoredEntity{
		Model:   &secretNote{},
		NewList: func() model.ModelSlice { return &secretNoteList{} },
		Store:   orm.GlobalStore(m.db, m.ids),
		Rules: model.Rules{
			Create: model.HaveNoBusinessRule,
			Read:   model.HaveNoBusinessRule,
		},
	})
}

// testSealer is an in-memory Sealer whose key is replaced whenever DestroySealer runs.
type testSealer struct{ key byte }

// sealerKeys hands each new sealer a key the previous ones never had: a random one-byte key repeated the destroyed
// key once in 255 runs, and the test then opened what a destroyed key sealed.
var sealerKeys atomic.Uint32

func newTestSealer() *testSealer {
	return &testSealer{key: byte(sealerKeys.Add(1)%255 + 1)}
}

func (s *testSealer) Seal(plain []byte) ([]byte, error) {
	out := make([]byte, 1+len(plain))
	out[0] = s.key
	for i, b := range plain {
		out[i+1] = b ^ s.key
	}
	return out, nil
}

func (s *testSealer) Open(sealed []byte) ([]byte, error) {
	if len(sealed) < 1 || sealed[0] != s.key {
		return nil, errors.New("cannot open with destroyed key")
	}
	out := make([]byte, len(sealed)-1)
	for i, b := range sealed[1:] {
		out[i] = b ^ s.key
	}
	return out, nil
}

type testEncryptionDevice struct {
	t         *testing.T
	mu        sync.Mutex
	sealers   map[string]*testSealer
	destroyed []string
	rawDBs    map[string]storage.Conn
}

func newTestEncryptionDevice(t *testing.T) *testEncryptionDevice {
	return &testEncryptionDevice{
		t:       t,
		sealers: make(map[string]*testSealer),
		rawDBs:  make(map[string]storage.Conn),
	}
}

func (d *testEncryptionDevice) sealer(name string) *testSealer {
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.sealers[name]
	if !ok {
		s = newTestSealer()
		d.sealers[name] = s
	}
	return s
}

func (d *testEncryptionDevice) OpenLocal(name string, _ ...model.Model) (storage.Conn, error) {
	d.mu.Lock()
	if _, hasKey := d.sealers[name]; !hasKey {
		delete(d.rawDBs, name)
	}
	raw, ok := d.rawDBs[name]
	if !ok {
		raw = mem.New()
		d.rawDBs[name] = raw
	}
	d.mu.Unlock()
	return columncipher.Wrap(raw, d.sealer(name))
}

func (d *testEncryptionDevice) DestroyLocal(name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.rawDBs, name)
	delete(d.sealers, name)
	d.destroyed = append(d.destroyed, name)
	return nil
}

func (d *testEncryptionDevice) destroyedCount(name string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, got := range d.destroyed {
		if got == name {
			n++
		}
	}
	return n
}

func (d *testEncryptionDevice) TryLock(string) (bool, error) { return true, nil }
func (d *testEncryptionDevice) Persist() (bool, error)         { return true, nil }
func (d *testEncryptionDevice) Listen(string, func())                  {}
func (d *testEncryptionDevice) Notices(string) events.Subscriber       { return nil }
func (d *testEncryptionDevice) WarnOnLeave(func() bool)                {}
func (d *testEncryptionDevice) Passkeys() webauthn.Ceremonies          { return nil }
func (d *testEncryptionDevice) Renew(_, _, _ string, done func(error)) { done(nil) }
func (d *testEncryptionDevice) Forget(_ string, done func(error))      { done(nil) }
func (d *testEncryptionDevice) Sign(userID, today, method, path, query, key string, body []byte, done func(string, string, error)) {
	done("X-Test-Permit", hex.EncodeToString([]byte(userID+"|"+today)), nil)
}

type localEncServer struct {
	t      *testing.T
	db     storage.Conn
	log    *changelog.Log
	ts     *httptest.Server
	addr   string
	url    string
	mu     sync.Mutex
	userID string
}

func newLocalEncServer(t *testing.T) *localEncServer {
	t.Helper()
	raw := mem.New()
	log, err := changelog.New(raw.(changelog.TxConn), func() model.Model { return &secretNote{} })
	if err != nil {
		t.Fatalf("changelog.New: %v", err)
	}
	s := &localEncServer{t: t, db: log, log: log, userID: "u1"}
	s.start()
	t.Cleanup(s.stop)
	return s
}

func (s *localEncServer) start() {
	r := &mock.Router{}
	r.Configure(mock.Config{
		Authn: func(next router.HandlerFunc) router.HandlerFunc {
			return func(ctx router.Context) {
				s.mu.Lock()
				uid := s.userID
				s.mu.Unlock()
				if uid != "" {
					ctx.SetUserID(uid)
				}
				next(ctx)
			}
		},
		Authorize: func(string, model.Resource, model.Action) bool { return true },
	})
	notesMod := secretNoteModule{db: orm.New(s.db), ids: &encTestIDs{}}
	if err := rpc.Mount(r, rpc.DefaultPrefix, nil, nil, nil, notesMod); err != nil {
		s.t.Fatalf("rpc.Mount: %v", err)
	}
	syncSrv, err := dbsync.NewServer(dbsync.ServerConfig{
		DB:        orm.New(s.db),
		Log:       s.log,
		Rules:     []dbsync.Rule{{Model: func() model.Model { return &secretNote{} }, Resource: "secret_note"}},
		Authorize: func(string, model.Resource, model.Action) bool { return true },
		Now:       wtime.NowNano,
	})
	if err != nil {
		s.t.Fatalf("dbsync.NewServer: %v", err)
	}
	syncSrv.MountAPI(r)

	h := routertest.Handler(r)
	mux := http.NewServeMux()
	mePath := rpc.DefaultPrefix + "/" + me.ModuleName + "/" + me.MeModel.Name
	mux.HandleFunc(mePath, func(w http.ResponseWriter, req *http.Request) {
		s.mu.Lock()
		uid := s.userID
		s.mu.Unlock()
		if uid == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`[{"id":"` + uid + `","name":"Test User"}]`))
	})
	mux.HandleFunc(auth.PathLogout, func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	})
	mux.Handle("/", h)

	ts := httptest.NewUnstartedServer(mux)
	if s.addr != "" {
		_ = ts.Listener.Close()
		ln, err := net.Listen("tcp", s.addr)
		if err != nil {
			s.t.Fatalf("listen %s: %v", s.addr, err)
		}
		ts.Listener = ln
	}
	ts.Start()
	s.ts, s.addr, s.url = ts, ts.Listener.Addr().String(), ts.URL
}

func (s *localEncServer) stop() {
	if s.ts != nil {
		s.ts.Close()
		s.ts = nil
	}
}

func openTestOfflineSession(t *testing.T, srvURL string, dev *testEncryptionDevice) (view.Session, router.Caller) {
	t.Helper()
	var screenCaller router.Caller
	app := appkit.App{
		TenantID: "t1",
		Name:     "acme",
		Timezone: "America/Santiago",
		Modules:  []model.ModuleDefinition{{Name: "notes"}},
		Log:      func(a ...any) { t.Log(a...) },
	}
	b := browser.Browser{
		Caller: rpc.NewCaller(srvURL),
		NewIDs: func() (model.IDGenerator, error) { return unixid.NewUnixID() },
		SignIn: []view.EntryScreen{fakeScreen(true)},
		Device: dev,
		Modules: []browser.Module{{
			Name:         "notes",
			LocalScreens: true,
			Tables:       []func() model.Model{func() model.Model { return &secretNote{} }},
			Offline: func(d browser.OfflineDeps) (crud.Module, error) {
				return secretNoteModule{db: d.DB, ids: d.IDs}, nil
			},
			Screens: func(d view.BrowserDeps) []view.Screen {
				screenCaller = d.Caller
				return nil
			},
		}},
	}
	ch := make(chan view.Session, 1)
	errCh := make(chan error, 1)
	browser.NewSession(app, b, func(s view.Session, err error) {
		if err != nil {
			errCh <- err
			return
		}
		ch <- s
	})
	select {
	case err := <-errCh:
		t.Fatalf("NewSession: %v", err)
	case s := <-ch:
		return s, screenCaller
	case <-time.After(5 * time.Second):
		t.Fatal("NewSession timed out")
	}
	return view.Session{}, nil
}

func TestLocalEncryption_SignOutDestroysKeyWhenQueueEmpty(t *testing.T) {
	_ = preferences.ForgetPerson()
	srv := newLocalEncServer(t)
	dev := newTestEncryptionDevice(t)

	s, _ := openTestOfflineSession(t, srv.url, dev)
	oldSealer := dev.sealer("t1-u1")
	sealed, err := oldSealer.Seal([]byte("nota clínica"))
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	s.SignOut()
	if got := dev.destroyedCount("t1-u1"); got != 1 {
		t.Fatalf("DestroySealer count = %d, want 1", got)
	}

	newSealer := dev.sealer("t1-u1")
	if _, err := newSealer.Open(sealed); err == nil {
		t.Fatal("new sealer after SignOut must not decrypt data sealed by destroyed key")
	}
}

func TestLocalEncryption_SignOutKeepsKeyWhenQueuePending(t *testing.T) {
	srv := newLocalEncServer(t)
	dev := newTestEncryptionDevice(t)

	s, screenCaller := openTestOfflineSession(t, srv.url, dev)

	// Stop server so the write stays queued in outbox_mutation.payload.
	srv.stop()
	createDone := make(chan error, 1)
	note := &secretNote{Body: "diagnóstico confidencial"}
	screenCaller.Call(
		router.Operation{Module: "notes", Entity: "secret_note", Action: model.Create},
		&crud.CreateArgs{Records: []model.Model{note}},
		nil,
		func(err error) { createDone <- err },
	)
	if err := <-createDone; err != nil {
		t.Fatalf("offline create: %v", err)
	}

	s.SignOut()
	if got := dev.destroyedCount("t1-u1"); got != 0 {
		t.Fatalf("DestroySealer count with pending queue = %d, want 0", got)
	}

	// Simulate another person opening the device later when server is back.
	srv.mu.Lock()
	srv.userID = "u2"
	srv.mu.Unlock()
	srv.start()

	_, _ = openTestOfflineSession(t, srv.url, dev)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if dev.destroyedCount("t1-u1") == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := dev.destroyedCount("t1-u1"); got != 1 {
		t.Fatalf("DestroySealer count after deliverOthers = %d, want 1", got)
	}

	var rows secretNoteList
	if err := orm.New(srv.db).Query(&secretNote{}).ReadList(&rows); err != nil {
		t.Fatalf("server orm Query: %v", err)
	}
	if len(rows) != 1 || rows[0].Body != "diagnóstico confidencial" {
		t.Fatalf("server rows = %+v, want plaintext 'diagnóstico confidencial'", rows)
	}
}

func TestLocalEncryption_SignInAgainAfterSignOutOpens(t *testing.T) {
	_ = preferences.ForgetPerson()
	srv := newLocalEncServer(t)
	dev := newTestEncryptionDevice(t)

	s, screenCaller := openTestOfflineSession(t, srv.url, dev)
	createDone := make(chan error, 1)
	note := &secretNote{Body: "nota tras reingreso"}
	screenCaller.Call(
		router.Operation{Module: "notes", Entity: "secret_note", Action: model.Create},
		&crud.CreateArgs{Records: []model.Model{note}},
		nil,
		func(err error) { createDone <- err },
	)
	if err := <-createDone; err != nil {
		t.Fatalf("create: %v", err)
	}

	s.SignOut()

	_, screenCaller2 := openTestOfflineSession(t, srv.url, dev)
	readDone := make(chan error, 1)
	var list secretNoteList
	screenCaller2.Call(
		router.Operation{Module: "notes", Entity: "secret_note", Action: model.Read},
		&crud.ReadArgs{},
		&list,
		func(err error) { readDone <- err },
	)
	if err := <-readDone; err != nil {
		t.Fatalf("read after re-sign-in: %v", err)
	}
	if len(list) != 1 || list[0].Body != "nota tras reingreso" {
		t.Fatalf("notes = %+v, want 1 note", list)
	}
}
