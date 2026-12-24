package backend

import (
	"sync"

	"webtyp.com/access"
	"webtyp.com/appkit"
	"webtyp.com/auth/authority"
	"webtyp.com/backoff"
	"webtyp.com/changelog"
	"webtyp.com/crud"
	"webtyp.com/dbsync"
	"webtyp.com/ddl"
	"webtyp.com/externalcalls"
	"webtyp.com/fmt"
	"webtyp.com/idempotency"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/preferences/mine"
	"webtyp.com/rbac"
	"webtyp.com/router"
	"webtyp.com/schedule"
	"webtyp.com/securityevent"
	"webtyp.com/storage"
	"webtyp.com/time"
)

const msgNoDatabase = "appkit: no database address — starting without a database; modules are not built"
const msgUnindexedRead = "appkit: a read filters by columns no index covers, declare one in the Definition:"

// Leftover column lines (D5): production never drops a column with data, it says so at every start.
const (
	msgLeftover         = "appkit: leftover column, the models no longer have it but it holds data:"
	msgLeftoverRows     = "rows:"
	msgLeftoverMore     = "or more"
	msgLeftoverMovedTo  = "copied to:"
	msgLeftoverNote     = "note:"
	msgLeftoversSkipped = "appkit: leftover columns not checked:"
	msgNoDDLCompiler    = "the database connection does not implement ddl.Compiler"
	msgNoSignIn         = "appkit: Backend.SignIn is empty — nobody can enter and every operation is denied"
	columnSeparator     = "."
)

// Built is the app built but not yet serving: what the server's HTTP layer needs (Authn, Authorize, Policy) and Mount,
// which publishes the operations. The main creates the HTTP server in between, because httpd.Config needs those three.
//
//	built, err := backend.Build(config.App, appbackend.Backend, appbackend.Server, backend.Locations{Database: dsn, Files: dir}, appbackend.Schema)
type Built struct {
	Authn     router.Middleware      // who the caller is (session); nil without sign-in
	Authorize model.Authorizer       // what the caller may do; denies everything without sign-in
	Policy    model.PolicyDescriber  // which role opens each resource (API explorer); nil when unknown
	Report    securityevent.Reporter // where the HTTP gate reports a refused permission (httpd.Config.Report)

	app     appkit.App
	backend Backend
	d       Deps
	ops     []crud.Module
	api     []router.APIModule // the sign-in's own routes (login, logout, /me)
	idem    *idempotency.Store // answers a repeated write once (Idempotency-Key); nil without a database
}

// Build checks what the app, its backend and its server declare, opens the database at dsn, builds the modules in
// App.Modules order, builds the sign-in and starts the external calls. It does not listen.
//
// With a database it also logs, one line each, the columns schema's models no longer have but that still hold
// data; it never drops them and never refuses to start. where.Database "" = no database: nothing is built and everything
// is denied. where.Files is the folder of uploaded files, given to every entity with a file field (crud.SetDefaultFiles).
func noSignedInBrowsers() int { return 0 }

func Build(app appkit.App, b Backend, s Server, where Locations, schema ddl.Schema) (*Built, error) {
	if err := check(app, b, s); err != nil {
		return nil, err
	}
	ids, err := s.NewIDs()
	if err != nil {
		return nil, err
	}
	zone, err := time.LoadZone(app.Timezone)
	if err != nil {
		return nil, appkit.ErrNoTimezone
	}
	if clockUnsynced != nil && clockUnsynced() {
		app.Log(msgClockUnsynced)
	}
	d := Deps{IDs: ids, Events: b.Events, Subscriber: b.Events, TenantID: app.TenantID, Zone: zone, Countries: app.Countries, Log: app.Log, SignedInBrowserCount: noSignedInBrowsers}
	out := &Built{app: app, backend: b, Authorize: DenyAll(app.Log)}
	if len(b.SignIn) > 0 {
		d.SignInAccounts = &lateAccounts{}
		if notices, route := userNotices(); notices != nil {
			d.Notices = notices
			if c, ok := notices.(interface{ OpenStreamCount() int }); ok {
				d.SignedInBrowserCount = c.OpenStreamCount
			}
			out.api = append(out.api, route)
		}
	}

	var store crud.FileStore
	if where.Files != "" {
		if store, err = openFiles(where.Files); err != nil {
			return nil, err
		}
	}
	crud.SetDefaultFiles(store)

	dsn := where.Database
	if dsn == "" {
		app.Log(msgNoDatabase)
		out.d = d
		return out, nil
	}
	if s.Database == nil {
		return nil, ErrNoOpen
	}
	conn, err := s.Database(dsn)
	if err != nil {
		return nil, err
	}
	reportUnindexed := newUnindexedReporter(app.Log)
	d.DB = orm.New(conn).WithUnindexedReport(reportUnindexed)
	warnLeftovers(conn, schema, app.Log)
	built := make([]builtModule, 0, len(app.Modules))
	d.built = &built // shared: a rule's Scope finds, when it runs, the modules built after it was declared
	rules, err := offlineRules(app, b, d)
	if err != nil {
		return nil, err
	}
	var changes *changelog.Log
	if len(rules) > 0 {
		if changes, err = logChanges(conn, rules); err != nil {
			return nil, err
		}
		d.DB = orm.New(changes).WithUnindexedReport(reportUnindexed) // every write of an offline table is logged: devices pull it
	}
	if out.idem, err = idempotency.New(d.DB, time.NowNano); err != nil {
		return nil, err
	}
	versioned, err := versionedTables(schema)
	if err != nil {
		return nil, err
	}
	keep := housekeeping{idem: out.idem, changes: changes, db: d.DB, versioned: versioned}
	if err := keep.run(); err != nil {
		return nil, err
	}

	policy, err := backoff.New(time.Second, 60*time.Second)
	if err != nil {
		return nil, err
	}
	q, err := externalcalls.New(d.DB, d.IDs, time.NowNano, policy)
	if err != nil {
		return nil, err
	}
	adapter := NewCallQueue(q)
	d.Queue = adapter
	crud.SetDefaultQueue(adapter)

	ops, err := buildModules(app, b, &d)
	if err != nil {
		return nil, err
	}
	if err := checkTables(ops, schema); err != nil {
		return nil, err
	}
	if err := startSchedule(app, &d, keep); err != nil {
		return nil, err
	}
	if err := out.entry(&d, b, s, &ops); err != nil {
		return nil, err
	}
	if len(rules) > 0 {
		devices, err := dbsync.NewServer(dbsync.ServerConfig{DB: d.DB, Log: changes, Rules: rules, Authorize: out.Authorize, Now: time.NowNano, Events: syncEvents()})
		if err != nil {
			return nil, err
		}
		out.api = append(out.api, devices) // /api/dbsync/… and the change notices (D17)
	}
	if hasExternalCalls(ops) {
		StartCallExecutor(q, NewCallRunner(ops), d.DB, 5*time.Second, app.Log)
	}
	bridgeEntityNotices(b.Events, d.Notices, ops)
	out.d, out.ops = d, ops
	if out.Report, err = securityevent.New(b.Events); err != nil {
		return nil, err
	}
	return out, nil
}

// entry builds the sign-in and the default grants on d.DB: they need rbac, which appkit builds itself.
func (out *Built) entry(d *Deps, b Backend, s Server, ops *[]crud.Module) error {
	var grants []model.Grant
	for _, m := range b.Modules {
		grants = append(grants, m.DefaultGrants...)
	}
	hasSignIn := len(b.SignIn) > 0
	if hasSignIn {
		grants = append(grants, authority.DefaultGrants...)
		grants = append(grants, mine.DefaultGrants...)
	} else {
		out.app.Log(msgNoSignIn)
	}
	if !hasSignIn && len(grants) == 0 {
		return nil
	}
	svc, err := rbac.New(d.DB)
	if err != nil {
		return err
	}
	if err := svc.SetGrants(out.app.TenantID, rbac.RoleAuthenticated, grants); err != nil {
		return err
	}
	if !hasSignIn {
		return nil
	}
	si, err := buildSignIn(*d, b.SignIn, b.Events, svc, s.SessionIdleMinutes)
	if err != nil {
		return err
	}
	if err := ensureAppRoles(out.app, si.access, svc); err != nil {
		return err
	}
	crud.SetDefaultUseResolver(moduleUseResolver(out.app.TenantID, out.app.Roles, svc))
	for _, p := range si.parts() {
		*d.built = append(*d.built, builtModule{name: p.ModelName(), v: p})
		if o, ok := p.(crud.Module); ok {
			*ops = append(*ops, o)
		}
	}
	prefs, err := mine.New(d.DB, d.IDs, out.app.TenantID) // each person's preferences: every app with a sign-in has them
	if err != nil {
		return err
	}
	*d.built = append(*d.built, builtModule{name: mine.Definition.Name, v: prefs})
	*ops = append(*ops, prefs)
	out.api = append(out.api, si.users)
	out.Authn, out.Authorize = si.authn, si.authz
	return nil
}

func check(app appkit.App, b Backend, s Server) error {
	switch {
	case app.Log == nil:
		return appkit.ErrNoLog
	case b.Events == nil:
		return ErrNoEvents
	case b.API == nil:
		return ErrNoAPI
	case s.NewIDs == nil:
		return ErrNoIDs
	}
	return checkParts(app, b)
}

// checkParts: every module of App.Modules has exactly one Module, and every Module is in App.Modules.
func checkParts(app appkit.App, b Backend) error {
	for _, def := range app.Modules {
		if !model.SupportsIndustry(def, app.Industry) {
			return fmt.ErrType(fmt.Err(def.Name, "does not support industry", string(app.Industry)), appkit.ErrUnsupportedIndustry)
		}
		if _, ok := partOf(b, def.Name); !ok {
			return fmt.ErrType(fmt.Err(def.Name), ErrNoPart)
		}
	}
	for _, m := range b.Modules {
		listed := false
		for _, def := range app.Modules {
			if def.Name == m.Name {
				listed = true
			}
		}
		if !listed {
			return fmt.ErrType(fmt.Err(m.Name), ErrUnlistedPart)
		}
		if m.Build == nil {
			return fmt.ErrType(fmt.Err(m.Name), ErrNoBuildFunc)
		}
	}
	return nil
}

func partOf(b Backend, name string) (Module, bool) {
	for _, m := range b.Modules {
		if m.Name == name {
			return m, true
		}
	}
	return Module{}, false
}

func ensureAppRoles(app appkit.App, acc *access.Module, svc *rbac.Service) error {
	for _, role := range app.Roles {
		if err := acc.EnsureRole(role.Code, role.Name, "", nil); err != nil {
			return err
		}
		var roleGrants []model.Grant
		for _, def := range app.Modules {
			roleGrants = append(roleGrants, rbac.GrantsForUse(def, role.UseFor(def.Name))...)
		}
		if err := svc.SetGrants(app.TenantID, role.Code, roleGrants); err != nil {
			return err
		}
	}
	return nil
}

// moduleUseResolver derives each caller's ModuleUse for module from their assigned RBAC roles and App.Roles.
// An administrator gets ManagesEverything; when a user holds multiple roles, the broadest use (lowest non-zero value) wins.
func moduleUseResolver(tenantID string, appRoles []model.Role, svc *rbac.Service) crud.UseResolver {
	return func(userID, module string) model.ModuleUse {
		roles, err := svc.GetUserRoles(tenantID, userID)
		if err != nil {
			return 0
		}
		var best model.ModuleUse
		for _, r := range roles {
			code := model.RoleCode(r.Code)
			if code == roleAdmin {
				return model.ManagesEverything
			}
			for _, def := range appRoles {
				if def.Code == code {
					if u := def.UseFor(module); u != 0 && (best == 0 || u < best) {
						best = u
					}
				}
			}
		}
		return best
	}
}

func startSchedule(app appkit.App, d *Deps, keep housekeeping) error {
	tasks := []schedule.Task{
		{
			Name: "appkit.housekeeping",
			When: schedule.Cron("30 3 * * *"),
			Run:  func(time.Unix) error { return keep.run() },
		},
	}
	if d.built != nil {
		for _, m := range *d.built {
			if s, ok := m.v.(schedule.Scheduled); ok {
				for _, t := range s.Tasks() {
					t.Name = m.name + "." + t.Name
					tasks = append(tasks, t)
				}
			}
		}
	}
	return (&schedule.Runner{
		DB:    d.DB,
		Zone:  d.Zone,
		Log:   app.Log,
		Tasks: tasks,
	}).Start()
}

// buildModules builds app.Modules in order on d.DB, appending each to d.built (so later modules find it).
// It returns the crud modules among them, for Mount.
func buildModules(app appkit.App, b Backend, d *Deps) (ops []crud.Module, err error) {
	if d.built == nil {
		built := make([]builtModule, 0, len(app.Modules))
		d.built = &built
	}
	add := func(name string, v model.ModuleNaming) {
		*d.built = append(*d.built, builtModule{name: name, v: v})
		if o, ok := v.(crud.Module); ok {
			ops = append(ops, o)
		}
	}
	for _, def := range app.Modules {
		part, _ := partOf(b, def.Name)
		v, err := part.Build(*d)
		if err != nil {
			return nil, fmt.ErrType(fmt.Err(def.Name), err)
		}
		_, isCrud := v.(crud.Module)
		p, isParts := v.(Parts)
		if !isCrud && !isParts {
			return nil, fmt.ErrType(fmt.Err(def.Name), ErrNotCrudModule)
		}
		add(def.Name, v)
		if isParts {
			for _, sub := range p.Parts() {
				add(sub.ModelName(), sub)
			}
		}
	}
	return ops, nil
}

// BuildModules builds the app's modules, in App.Modules order, all on db. An import passes its transaction,
// so every write rolls back with it. The sign-in is not built: an import is not a person entering.
//
//	plan := dataimport.Plan[backend.Deps]{
//		Build: func(tx *orm.DB) (backend.Deps, error) { return backend.BuildModules(config.App, appbackend.Backend, appbackend.Server, tx) },
//	}
//	// in a step: m, err := backend.FindBuiltModule(s.Modules, authority.ModuleName)
func BuildModules(app appkit.App, b Backend, s Server, db *orm.DB) (Deps, error) {
	if db == nil {
		return Deps{}, ErrNoDatabase
	}
	if err := check(app, b, s); err != nil {
		return Deps{}, err
	}
	ids, err := s.NewIDs()
	if err != nil {
		return Deps{}, err
	}
	zone, err := time.LoadZone(app.Timezone)
	if err != nil {
		return Deps{}, appkit.ErrNoTimezone
	}
	policy, err := backoff.New(time.Second, 60*time.Second)
	if err != nil {
		return Deps{}, err
	}
	q, err := externalcalls.New(db, ids, time.NowNano, policy)
	if err != nil {
		return Deps{}, err
	}
	d := Deps{DB: db, IDs: ids, Events: b.Events, Subscriber: b.Events, TenantID: app.TenantID, Zone: zone, Countries: app.Countries, Log: app.Log, Queue: NewCallQueue(q), SignedInBrowserCount: noSignedInBrowsers}
	if _, err := buildModules(app, b, &d); err != nil {
		return Deps{}, err
	}
	return d, nil
}

// Mount publishes the built operations on r with the API and the agents the backend chose, then the app's own routes
// and extra mounts (dev tools), which receive the policy.
//
//	err = built.Mount(srv.Router(), devtools.Server(appbackend.Schema)...)
func (out *Built) Mount(r router.Router, mounts ...func(r router.Router, policy model.PolicyDescriber) error) error {
	b := out.backend
	if out.idem != nil {
		r.Use(out.idem.Middleware()) // before any route: a repeated write is answered once
	}
	if err := b.API.MountOperations(r, out.ops, b.Public, out.d.Events, out.app.Log); err != nil {
		return err
	}
	if b.Agents != nil {
		tools, err := agentTools(out.app, out.Authorize, out.d.Events, out.ops)
		if err != nil {
			return err
		}
		if err := b.Agents.MountTools(r, out.app.TenantID, out.Authorize, tools); err != nil {
			return err
		}
	}
	for _, m := range out.api {
		m.MountAPI(r)
	}
	for _, mount := range mounts {
		if err := mount(r, out.Policy); err != nil {
			return err
		}
	}
	if b.Routes != nil {
		b.Routes(r)
	}
	return nil
}

// DenyAll is the default-deny Authorizer used when there is no sign-in.
func DenyAll(logger func(...any)) model.Authorizer {
	return func(userID string, resource model.Resource, action model.Action) bool {
		if logger != nil {
			logger("appkit: DENY (no sign-in configured) — resource:", resource, "action:", action, "userID:", userID)
		}
		return false
	}
}

// warnLeftovers logs each column the database keeps although no model of schema has it, because it holds data
// (ddl.Leftovers, read-only). A database that cannot be checked is logged too; neither stops the server.
func warnLeftovers(conn storage.Conn, schema ddl.Schema, logger func(...any)) {
	if len(schema.Steps) == 0 {
		return
	}
	compiler, ok := conn.(ddl.Compiler)
	if !ok {
		logger(msgLeftoversSkipped, msgNoDDLCompiler)
		return
	}
	tables, err := ddl.Capture(schema.Steps)
	if err != nil {
		logger(msgLeftoversSkipped, err)
		return
	}
	left, err := ddl.New(conn, compiler).Leftovers(tables, schema.Removed)
	if err != nil {
		logger(msgLeftoversSkipped, err)
		return
	}
	for _, l := range left {
		line := []any{msgLeftover, l.Table + columnSeparator + l.Column, msgLeftoverRows, l.Rows}
		if l.More {
			line = append(line, msgLeftoverMore)
		}
		if l.Removed.MovedTo != "" {
			line = append(line, msgLeftoverMovedTo, l.Removed.MovedTo)
		}
		if l.Removed.Note != "" {
			line = append(line, msgLeftoverNote, l.Removed.Note)
		}
		logger(line...)
	}
}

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

func newUnindexedReporter(log func(...any)) func(table string, fields []string) {
	if log == nil {
		return func(string, []string) {}
	}
	var mu sync.Mutex
	var seen []string
	const sep = ","
	const tableSep = ":"
	return func(table string, fields []string) {
		key := table + tableSep + fmt.JoinSlice(fields, sep)
		mu.Lock()
		for _, s := range seen {
			if s == key {
				mu.Unlock()
				return
			}
		}
		seen = append(seen, key)
		mu.Unlock()
		log(msgUnindexedRead, table, fields)
	}
}

// checkTables fails with ErrNoTable, naming module.entity, when an entity a
// module stores (it has a primary key and is not a wire format) has no table
// in any migration step: in production its first write would fail with
// «relation does not exist», while a test database that creates tables on its
// own hides it.
func checkTables(ops []crud.Module, schema ddl.Schema) error {
	tables, err := ddl.Capture(schema.Steps)
	if err != nil {
		return err
	}
	have := make(map[string]bool, len(tables))
	for _, t := range tables {
		have[t.Model.ModelName()] = true
	}
	for _, o := range ops {
		def := o.Definition()
		for _, e := range def.Entities {
			if e.Wire || !stored(e.Fields) || have[e.Name] {
				continue
			}
			return fmt.ErrType(fmt.Err(def.Name+columnSeparator+e.Name), ErrNoTable)
		}
	}
	return nil
}

// stored reports whether an entity is kept in a table: it has a primary key.
func stored(fields model.Fields) bool {
	for _, f := range fields {
		if f.IsPK() {
			return true
		}
	}
	return false
}
