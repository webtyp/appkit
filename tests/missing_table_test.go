package tests

import (
	"errors"
	"strings"
	"testing"

	"webtyp.com/appkit"
	"webtyp.com/appkit/backend"
	"webtyp.com/auth"
	"webtyp.com/crud"
	"webtyp.com/ddl"
	"webtyp.com/events/inprocess"
	"webtyp.com/model"
	"webtyp.com/rpc"
	"webtyp.com/storage"
	"webtyp.com/storage/mem"
	"webtyp.com/unixid"
)

// schemaOf is the migration a module's migrate package would declare: one
// table per stored entity of def.
func schemaOf(def model.ModuleDefinition) ddl.Schema {
	return ddl.Schema{Steps: []ddl.Step{{Name: def.Name, Run: func(conn ddl.Execer, c ddl.Compiler) error {
		db := ddl.New(conn, c)
		for _, e := range def.Entities {
			if err := db.SyncSchema(e.Name, e.Fields); err != nil {
				return err
			}
		}
		return nil
	}}}}
}

// roomsApp is an app with one module, rooms, that stores the entity room.
func roomsApp() (appkit.App, backend.Backend, backend.Server, model.ModuleDefinition) {
	def := model.ModuleDefinition{
		Name:       "rooms",
		Industries: model.AnyIndustry(),
		Entities: []model.Definition{{
			Name:   "room",
			Allow:  model.Read,
			Rules:  model.Rules{Read: model.AddMyBusinessRule},
			Fields: model.Fields{{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}}},
		}},
	}
	mod := &useProbeMod{def: def, onRead: func(crud.CurrentUser) {}}
	app := appkit.App{Name: "Rooms", TenantID: "rooms", Timezone: "UTC", Modules: []model.ModuleDefinition{def}, Log: func(...any) {}}
	b := backend.Backend{
		Events: &inprocess.Broker{},
		API:    rpc.JSON{},
		SignIn: []auth.Mode{&fakeMode{}},
		Modules: []backend.Module{{
			Name:  "rooms",
			Build: func(backend.Deps) (model.ModuleNaming, error) { return mod, nil },
		}},
	}
	conn := mem.New()
	s := backend.Server{
		Database: func(string) (storage.Conn, error) { return conn, nil },
		NewIDs:   func() (model.IDGenerator, error) { return unixid.NewUnixID() },
	}
	return app, b, s, def
}

// TestBuild_StoredEntityWithoutMigrationRefusesToStart is C15: a module in
// App.Modules whose migrate package the app lacked passed every test (the
// test database creates tables on its own) and failed in production with
// «relation "software_update_apply" does not exist».
func TestBuild_StoredEntityWithoutMigrationRefusesToStart(t *testing.T) {
	app, b, s, _ := roomsApp()
	_, err := backend.Build(app, b, s, backend.Locations{Database: "mem"}, ddl.Schema{})
	if !errors.Is(err, backend.ErrNoTable) {
		t.Fatalf("want ErrNoTable, got %v", err)
	}
	if !strings.Contains(err.Error(), "rooms.room") {
		t.Errorf("the error must name module.entity: %v", err)
	}
}

func TestBuild_StoredEntityWithItsMigrationStarts(t *testing.T) {
	app, b, s, def := roomsApp()
	t.Cleanup(func() { crud.SetDefaultUseResolver(nil) })
	if _, err := backend.Build(app, b, s, backend.Locations{Database: "mem"}, schemaOf(def)); err != nil {
		t.Fatal(err)
	}
}
