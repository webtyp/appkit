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
