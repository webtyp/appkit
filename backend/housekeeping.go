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
