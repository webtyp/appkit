---
PLAN: "feat: appkit forgets what no longer serves once a day (idempotency, change log, versions) and warns when the server's clock is not kept in step (D24, D25)"
EXECUTOR: local
REVIEWER: none
---

> Read AGENTS.md at the repo root before any change.
> **Local execution:** when the delivery check passes, mark it 🟢 local in the F4 row of
> `veltylabs/mjosefa-cms/docs/OFFLINE_FIRST_MASTER_PLAN.md` and stop. Never push, tag or publish (skill `master-plan`
> «Local execution»). Keep the local work of other waves.

# crud + appkitc + appkit — the daily cleanup and the server's clock (offline-first F4·4b)

Master: `veltylabs/mjosefa-cms/docs/OFFLINE_FIRST_MASTER_PLAN.md` (D24, D25). Runs after `crud/docs/PLAN_VERSIONS.md`
(F4·2) and `dbsync/docs/PLAN_RETENTION.md` (F4·3). Three repos, in this order: `crud`, `appkitc`, `appkit`. Each
`go.mod` gains the `replace` lines it lacks to the repos changed by F4·1–F4·3 (`unixid`, `model`, `definitionc`,
`changelog`, `crud`, `dbsync`, as `../x`), then `go mod tidy`.

## Why

- **D24** «A single daily job of appkit applies everything.» Today appkit purges the idempotency answers only at start,
  and nothing calls `crud.PurgeVersions` (F4·2) or `changelog.Trim` (F4·3). And no migration creates `record_version`.
- **D25** The server is the reference of time for every device: a server whose clock drifts makes every device drift
  with it. Linux says whether NTP keeps the clock in step (`adjtimex`); appkit logs a warning at start when it does not.
  Nothing depends on the router or the network: any time source the machine uses (systemd-timesyncd, chrony, the
  hypervisor) counts.

## Design gate

1. **Prior art:** `idempotency.Store.Purge` at start (kept, now daily); `externalcalls` executor (`time.AfterFunc`
   loop); SQL:2011 `HISTORY_RETENTION_PERIOD` (the table says, a background job deletes); `timedatectl`'s
   «System clock synchronized» is the same `adjtimex` answer.
2. **Novice-name test:** `crud/migrate.Migrate`; private `housekeeping`, `keepDeletionsDays`, `clockUnsynced`.
3. **Complexity ledger:** `crud` +1 package (`migrate`); `appkitc` +1 migration step; `appkit` +1 private type,
   +1 linux file, 0 exported symbols.
4. **Where it belongs:** the table's migration is `crud`'s (it owns `record_version`); always migrating it is
   `appkitc`'s (like `changelog`); when the cleanup runs and the start-up warning are `appkit`'s (it builds the server).
5. **What it deletes:** the start-only `out.idem.Purge` call of `Build`.

## Stage 1 — `crud` (apply exactly)

New `migrate/migrate.go`:

```go
package migrate

import (
	"webtyp.com/crud"
	"webtyp.com/ddl"
)

// Migrate creates record_version, the history of the tables that keep versions (D23). Every app runs it
// (appkitc lists it); a table without versions leaves it empty.
func Migrate(conn ddl.Execer, compiler ddl.Compiler) error {
	return ddl.New(conn, compiler).Sync(&crud.Version{})
}
```

New `tests/migrate_test.go` (`package tests`, no build tag):

```go
// Migrate creates record_version.
func TestMigrate_CreatesRecordVersion(t *testing.T) {
	tables, err := ddl.Capture([]ddl.Step{{Name: "migrate", Run: migrate.Migrate}})
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if len(tables) != 1 || tables[0].Model.ModelName() != crud.VersionModel.Name {
		t.Fatalf("got %+v, want record_version", tables)
	}
}
```

(imports `testing`, `webtyp.com/crud`, `webtyp.com/crud/migrate`, `webtyp.com/ddl`). `docs/TESTS.md`: its row.
`README.md` «Versions»: «`crud/migrate` creates `record_version`; appkitc runs it in every app.»

## Stage 2 — `appkitc` (apply exactly)

`migrations.go`, the `const` block of offline tables gains:

```go
	versionsMigrationName    = "versions"
	versionsMigrationPath    = "webtyp.com/crud/migrate"
```

and its comment ends «… and registers each device (dbsync), and keeps the versions of the tables that declare
KeepVersions (crud).» The list in the `for _, st := range []migrationStepData{…}` loop gains, after the `dbsync` line:

```go
		{Name: versionsMigrationName, Alias: "crudmigrate", ImportPath: versionsMigrationPath},
```

`tests/maingen_test.go`, the list of offline steps (after `{Name: "dbsync", …}`) gains
`` `{Name: "versions", Run: crudmigrate.Migrate}`, ``. Regenerate the fixture: `APPKITC_UPDATE_FIXTURE=1 gotest`, then
`gotest`.

## Stage 3 — `appkit` (apply exactly)

New `backend/housekeeping.go`:

```go
package backend

import (
	"webtyp.com/changelog"
	"webtyp.com/crud"
	"webtyp.com/ddl"
	"webtyp.com/idempotency"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/time"
)

// keepDeletionsDays is how many days the change log remembers a deletion (D24): a device away longer copies its
// tables again (dbsync), so it only has to outlast a normal absence.
const keepDeletionsDays = 30

const (
	dayMs           = 24 * 60 * 60 * 1000
	nanosPerDay     = int64(24*60*60) * 1_000_000_000
	msgHousekeeping = "appkit: the daily cleanup failed, it runs again tomorrow:"
)

// housekeeping forgets what no longer serves (D24), at start and then once a day: the answers kept for a repeated
// write (idempotencyKeep), the change log's deletions older than keepDeletionsDays, and the versions of each table
// older than its KeepVersions.
type housekeeping struct {
	idem      *idempotency.Store
	changes   *changelog.Log // nil when no module works offline
	db        *orm.DB
	versioned []versionedTable
}

type versionedTable struct {
	name string
	keep model.Days
}

func (h housekeeping) run() error {
	now := time.NowNano()
	if _, err := h.idem.Purge(now - idempotencyKeep); err != nil {
		return err
	}
	if h.changes != nil {
		if err := h.changes.Trim(int64(now)/nanosPerDay, keepDeletionsDays); err != nil {
			return err
		}
	}
	store := orm.GlobalStore(h.db, nil)
	for _, v := range h.versioned {
		if err := crud.PurgeVersions(store, v.name, int64(now)-int64(v.keep)*nanosPerDay); err != nil {
			return err
		}
	}
	return nil
}

// daily runs run once a day from now on; a failure is logged and the next day tries again.
func (h housekeeping) daily(log func(...any)) {
	time.AfterFunc(dayMs, func() {
		if err := h.run(); err != nil {
			log(msgHousekeeping, err)
		}
		h.daily(log)
	})
}

// versionedTables are the tables of schema whose model keeps versions (model.Versioned).
func versionedTables(schema ddl.Schema) ([]versionedTable, error) {
	if len(schema.Steps) == 0 {
		return nil, nil
	}
	tables, err := ddl.Capture(schema.Steps)
	if err != nil {
		return nil, err
	}
	var out []versionedTable
	for _, t := range tables {
		if v, ok := t.Model.(model.Versioned); ok {
			out = append(out, versionedTable{name: t.Model.ModelName(), keep: v.KeepVersions()})
		}
	}
	return out, nil
}
```

`backend/build.go`, `Build`: the block

```go
	if _, err := out.idem.Purge(time.NowNano() - idempotencyKeep); err != nil {
		return nil, err
	}
```

becomes

```go
	versioned, err := versionedTables(schema)
	if err != nil {
		return nil, err
	}
	keep := housekeeping{idem: out.idem, changes: changes, db: d.DB, versioned: versioned}
	if err := keep.run(); err != nil {
		return nil, err
	}
	keep.daily(app.Log)
```

and right after the `zone, err := time.LoadZone(…)` block:

```go
	if clockUnsynced != nil && clockUnsynced() {
		app.Log(msgClockUnsynced)
	}
```

New `backend/clock.go`:

```go
package backend

// msgClockUnsynced: every device takes its time from this server (D25), so its clock must be kept in step.
const msgClockUnsynced = "appkit: this server's clock is not kept in step by any time source — every device takes its time from it: turn time sync on (timedatectl set-ntp true)"

// clockUnsynced reports whether this machine says its clock is not kept in step; nil where the system cannot tell.
var clockUnsynced func() bool
```

New `backend/clock_linux.go`:

```go
package backend

import "syscall"

// timeError is adjtimex's answer when no time source keeps the clock in step (TIME_ERROR).
const timeError = 5

func init() { clockUnsynced = kernelSaysUnsynced }

// kernelSaysUnsynced asks the kernel (adjtimex, read only) whether a time source keeps the clock in step.
func kernelSaysUnsynced() bool {
	var tx syscall.Timex
	state, err := syscall.Adjtimex(&tx)
	return err == nil && state == timeError
}
```

New `tests/housekeeping_test.go` (`package tests`, no build tag; imports `testing`, `webtyp.com/appkit/backend`,
`webtyp.com/changelog`, `webtyp.com/crud`, `webtyp.com/ddl`, `webtyp.com/model`, `webtyp.com/orm`,
`webtyp.com/storage`, `webtyp.com/storage/mem`, `webtyp.com/time`):

```go
// chart is a table that keeps its versions 30 days.
type chart struct{}

func (*chart) ModelName() string { return "chart" }
func (*chart) Schema() []model.Field {
	return []model.Field{{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}}}
}
func (*chart) Pointers() []any                { return nil }
func (c *chart) IsNil() bool                  { return c == nil }
func (*chart) EncodeFields(model.FieldWriter) {}
func (*chart) DecodeFields(model.FieldReader) {}
func (*chart) KeepVersions() model.Days       { return 30 }

var chartSchema = ddl.Schema{Steps: []ddl.Step{{Name: "charts", Run: func(conn ddl.Execer, c ddl.Compiler) error {
	return ddl.New(conn, c).Sync(&chart{})
}}}}

const nanosPerDay = int64(24*60*60) * 1_000_000_000

// At start appkit forgets the versions older than what their table keeps, and keeps the others (D24).
func TestHousekeeping_PurgesExpiredVersions(t *testing.T) {
	conn := mem.New()
	db := orm.New(conn)
	now := int64(time.NowNano())
	for _, v := range []*crud.Version{
		{Id: "old", TableName: "chart", RowId: "c1", WrittenAt: now - 40*nanosPerDay},
		{Id: "recent", TableName: "chart", RowId: "c1", WrittenAt: now - nanosPerDay},
	} {
		if err := db.Create(v); err != nil {
			t.Fatal(err)
		}
	}
	app, b, s := kit()
	s.Database = func(string) (storage.Conn, error) { return conn, nil }
	if _, err := backend.Build(app, b, s, backend.Locations{Database: "mem"}, chartSchema); err != nil {
		t.Fatal(err)
	}
	if db.Query(&crud.Version{}).Where("id").Eq("old").ReadOne() == nil {
		t.Fatal("the version written 40 days ago must be gone")
	}
	if err := db.Query(&crud.Version{}).Where("id").Eq("recent").ReadOne(); err != nil {
		t.Fatalf("yesterday's version must stay: %v", err)
	}
}

// With a module that works offline, the cleanup notes today's head in the change log: Trim runs (D24).
func TestHousekeeping_TrimsTheChangeLog(t *testing.T) {
	conn := mem.New()
	app, b, s := kit(offlinePart())
	s.Database = func(string) (storage.Conn, error) { return conn, nil }
	if _, err := backend.Build(app, b, s, backend.Locations{Database: "mem"}, ddl.Schema{}); err != nil {
		t.Fatal(err)
	}
	marks, err := changelog.ReadAllMark(orm.New(conn).Query(&changelog.Mark{}))
	today := int64(time.NowNano()) / nanosPerDay
	if err != nil || len(marks) != 1 || marks[0].Day != today {
		t.Fatalf("marks %+v (%v), want one for day %d", marks, err, today)
	}
}
```

`docs/TESTS.md`: both rows. `README.md` and `docs/ARCHITECTURE.md`: one paragraph «Daily cleanup» (what it forgets,
when, `keepDeletionsDays`, failures logged and retried the next day) and one line on the clock warning.

## Delivery check

```bash
gotest                                       # in crud/ ✅ (TestMigrate_CreatesRecordVersion)
gotest                                       # in appkitc/ ✅ (fixture regenerated: contains crudmigrate.Migrate)
gotest                                       # in appkit/ ✅ (TestHousekeeping_*)
grep -n "idem.Purge" ../appkit/backend/build.go    # → empty
grep -rn "^//go:build" ../appkit/backend/clock*.go ../appkit/tests/housekeeping_test.go ../crud/migrate ../crud/tests/migrate_test.go   # → empty
```
