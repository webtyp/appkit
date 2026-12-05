//go:build !wasm

package tests

import (
	"errors"
	"testing"

	"webtyp.com/appkit"
	"webtyp.com/appkit/backend"
	"webtyp.com/auth"
	"webtyp.com/crud"
	"webtyp.com/ddl"
	"webtyp.com/events/inprocess"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/rbac"
	"webtyp.com/router"
	"webtyp.com/rpc"
	"webtyp.com/storage"
	"webtyp.com/storage/mem"
	"webtyp.com/unixid"
)

func TestBuild_RejectsUnsupportedIndustry(t *testing.T) {
	def := model.ModuleDefinition{
		Name:       "clinical_encounter",
		Industries: []model.Industry{model.IndustryHumanHealth},
	}
	app := appkit.App{
		Name:     "Clinic",
		TenantID: "clinic",
		Timezone: "UTC",
		Industry: model.IndustryGeneralBusiness,
		Modules:  []model.ModuleDefinition{def},
		Log:      func(...any) {},
	}
	b := backend.Backend{
		Events: &inprocess.Broker{},
		API:    rpc.JSON{},
		Modules: []backend.Module{{
			Name:  "clinical_encounter",
			Build: func(d backend.Deps) (model.ModuleNaming, error) { return namedMod{"clinical_encounter"}, nil },
		}},
	}
	s := backend.Server{NewIDs: func() (model.IDGenerator, error) { return unixid.NewUnixID() }}

	_, err := backend.Build(app, b, s, backend.Locations{Database: ""}, ddl.Schema{})
	if !errors.Is(err, appkit.ErrUnsupportedIndustry) {
		t.Fatalf("want ErrUnsupportedIndustry, got %v", err)
	}
}

func TestBuild_EnsuresAppRolesAndModuleUseGrants(t *testing.T) {
	conn := mem.New()
	def := model.ModuleDefinition{
		Name:       "clients",
		Industries: model.AnyIndustry(),
		Entities: []model.Definition{{
			Name:  "client",
			Allow: model.AllActions,
			Fields: model.Fields{
				{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}},
			},
		}},
	}
	app := appkit.App{
		Name:     "Clinic",
		TenantID: "clinic",
		Timezone: "UTC",
		Industry: model.IndustryHumanHealth,
		SignIn:   []auth.Mode{&fakeMode{}},
		Roles: []model.Role{
			{Code: "reception", Name: "Reception", Use: model.WorksWithAllRecords},
		},
		Modules: []model.ModuleDefinition{def},
		Log:     func(...any) {},
	}
	b := backend.Backend{
		Events: &inprocess.Broker{},
		API:    rpc.JSON{},
		Modules: []backend.Module{{
			Name:  "clients",
			Build: func(d backend.Deps) (model.ModuleNaming, error) { return namedMod{"clients"}, nil },
		}},
	}
	s := backend.Server{
		Database: func(string) (storage.Conn, error) { return conn, nil },
		NewIDs:   func() (model.IDGenerator, error) { return unixid.NewUnixID() },
	}

	_, err := backend.Build(app, b, s, backend.Locations{Database: "mem"}, ddl.Schema{})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := rbac.New(orm.New(conn))
	if err != nil {
		t.Fatal(err)
	}
	role, err := svc.GetRoleByCode("clinic", "reception")
	if err != nil || role == nil || role.Name != "Reception" {
		t.Fatalf("expected reception role in rbac, got %+v, err=%v", role, err)
	}
}

func TestBuild_ResolvesModuleUseFromUserRoles(t *testing.T) {
	conn := mem.New()
	def := model.ModuleDefinition{
		Name:       "rooms",
		Industries: model.AnyIndustry(),
		Entities: []model.Definition{{
			Name:  "room",
			Allow: model.Read,
			Rules: model.Rules{Read: model.AddMyBusinessRule},
			Fields: model.Fields{
				{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}},
			},
		}},
	}
	var seenUse model.ModuleUse
	mod := &useProbeMod{def: def, onRead: func(a crud.CurrentUser) { seenUse = a.Use }}
	app := appkit.App{
		Name:     "Clinic",
		TenantID: "clinic",
		Timezone: "UTC",
		Industry: model.IndustryHumanHealth,
		SignIn:   []auth.Mode{&fakeMode{}},
		Roles: []model.Role{
			{
				Code:      "practitioner",
				Name:      "Practitioner",
				Use:       model.WorksWithAllRecords,
				Overrides: []model.ModuleUseOverride{{Module: "rooms", Use: model.SeesOwnRecords}},
			},
		},
		Modules: []model.ModuleDefinition{def},
		Log:     func(...any) {},
	}
	b := backend.Backend{
		Events: &inprocess.Broker{},
		API:    rpc.JSON{},
		Modules: []backend.Module{{
			Name:  "rooms",
			Build: func(d backend.Deps) (model.ModuleNaming, error) { return mod, nil },
		}},
	}
	s := backend.Server{
		Database: func(string) (storage.Conn, error) { return conn, nil },
		NewIDs:   func() (model.IDGenerator, error) { return unixid.NewUnixID() },
	}
	t.Cleanup(func() { crud.SetDefaultUseResolver(nil) })

	if _, err := backend.Build(app, b, s, backend.Locations{Database: "mem"}, ddl.Schema{}); err != nil {
		t.Fatal(err)
	}
	svc, err := rbac.New(orm.New(conn))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignRoleByCode("clinic", "doc-1", "practitioner"); err != nil {
		t.Fatal(err)
	}

	caller := crud.LoopbackActingAs(nil, "doc-1", mod)
	var out probeList
	var callErr error
	caller.Call(router.Operation{Module: "rooms", Entity: "room", Action: model.Read}, &crud.ReadArgs{}, &out, func(err error) { callErr = err })
	if callErr != nil {
		t.Fatal(callErr)
	}
	if seenUse != model.SeesOwnRecords {
		t.Fatalf("expected SeesOwnRecords for practitioner on rooms, got %v", seenUse)
	}
}

type probeRow struct{ ID string }

func (*probeRow) ModelName() string { return "room" }
func (*probeRow) Schema() []model.Field {
	return []model.Field{{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}}}
}
func (r *probeRow) Pointers() []any                   { return []any{&r.ID} }
func (r *probeRow) IsNil() bool                       { return r == nil }
func (r *probeRow) EncodeFields(w model.FieldWriter)  { w.String("id", r.ID) }
func (r *probeRow) DecodeFields(rd model.FieldReader) { r.ID, _ = rd.String("id") }

type probeList []*probeRow

func (l *probeList) Len() int                         { return len(*l) }
func (l *probeList) At(i int) model.Fielder           { return (*l)[i] }
func (l *probeList) Append() model.Fielder            { r := &probeRow{}; *l = append(*l, r); return r }
func (l *probeList) IsNil() bool                      { return l == nil }
func (l *probeList) FielderSlice() model.FielderSlice { return l }
func (l *probeList) EncodeFields(model.FieldWriter)   {}
func (l *probeList) DecodeFields(model.FieldReader)   {}

type useProbeMod struct {
	def    model.ModuleDefinition
	onRead func(crud.CurrentUser)
}

func (m *useProbeMod) ModelName() string                  { return m.def.Name }
func (m *useProbeMod) Definition() model.ModuleDefinition { return m.def }
func (m *useProbeMod) MountOperations(r crud.Registry) {
	r.AddReadOnlyEntity(&probeRow{}, nil, func(a crud.CurrentUser, _ crud.ReadArgs, _ model.Model) (model.ModelSlice, error) {
		m.onRead(a)
		return &probeList{}, nil
	})
}
