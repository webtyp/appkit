package tests

import (
	"testing"

	"webtyp.com/appkit/backend"
	"webtyp.com/changelog"
	"webtyp.com/crud"
	"webtyp.com/ddl"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/storage"
	"webtyp.com/storage/mem"
	"webtyp.com/time"
)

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
	var marks changelog.MarkList
	err := orm.New(conn).Query(&changelog.Mark{}).ReadList(&marks)
	today := int64(time.NowNano()) / nanosPerDay
	if err != nil || len(marks) != 1 || marks[0].Day != today {
		t.Fatalf("marks %+v (%v), want one for day %d", marks, err, today)
	}
}
