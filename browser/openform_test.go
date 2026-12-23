// Root-level test (justified): exercises moduleScreens (watch, opener) — the registry behind BrowserDeps.OpenForm is
// built inside Run from the layout, which never returns; exporting it only for a test is forbidden (testing skill).

package browser

import (
	"errors"
	"testing"

	"webtyp.com/dom"
	"webtyp.com/fmt"
	"webtyp.com/model"
	"webtyp.com/unixid"
	"webtyp.com/view"
)

// savingPresenter is a menu presenter that creates records (view.Saver); listOnly is one that does not.
type savingPresenter struct {
	view.Presenter
	name string
}

func (savingPresenter) Save([]model.Model, func(error)) {}

type listOnly struct{ view.Presenter }

// fakeForms is the layout's RecordForms: it keeps the last form asked for.
type fakeForms struct{ got *view.RecordForm }

func (f *fakeForms) NewRecordForm(r view.RecordForm) dom.Component { f.got = &r; return nil }

// OpenForm opens the form of the screen that creates records of the module named, with the start fields and the
// permissions of whoever is signed in when it opens — not when the screens were built (ARCHITECTURE D96).
func TestOpenForm_OpensTheModuleScreenThatCreatesWithItsStartFields(t *testing.T) {
	patients := savingPresenter{name: "patients"}
	mods := []Module{
		{Name: "booking", Screens: func(view.BrowserDeps) []view.Screen { return []view.Screen{{ID: "desk", Presenter: listOnly{}}} }},
		{Name: "client_directory", Screens: func(view.BrowserDeps) []view.Screen {
			return []view.Screen{{ID: "group", Children: []view.Screen{{ID: "reports", Presenter: listOnly{}}, {ID: "patients", Presenter: patients}}}}
		}},
	}
	reg := &moduleScreens{}
	watched := reg.watch(mods)
	if mods[0].Screens == nil || &watched[0] == &mods[0] {
		t.Fatal("watch must return a copy and leave the caller's modules as they were")
	}
	ids, _ := unixid.NewUnixID()
	d := view.BrowserDeps{IDs: ids}
	forms := &fakeForms{}
	open := reg.opener(forms, &d, func(...any) { t.Error("nothing should be logged") })
	for _, m := range watched {
		m.Screens(d)
	}
	d.Can = func(model.Resource, model.Action) bool { return true } // signed in after the screens were built

	open("client_directory", []fmt.KeyValue{{Key: "rut", Value: "12345678-5"}}, func(view.RecordResult) {}, func() {})
	if forms.got == nil {
		t.Fatal("OpenForm must ask the layout for the form")
	}
	if p, ok := forms.got.Presenter.(savingPresenter); !ok || p.name != "patients" {
		t.Errorf("the form is the module's screen that creates records, got %#v", forms.got.Presenter)
	}
	if len(forms.got.Start) != 1 || forms.got.Start[0].Value != "12345678-5" {
		t.Errorf("the start fields reach the form, got %v", forms.got.Start)
	}
	if forms.got.Can == nil || forms.got.IDs == nil {
		t.Error("the form gets the ids and the permissions of whoever is signed in now")
	}
}

// A module without a screen that creates records cannot open a form: it is logged by name and nothing opens.
func TestOpenForm_ModuleWithoutCreatingScreenIsLogged(t *testing.T) {
	reg := &moduleScreens{}
	watched := reg.watch([]Module{{Name: "booking", Screens: func(view.BrowserDeps) []view.Screen { return []view.Screen{{ID: "desk", Presenter: listOnly{}}} }}})
	d := view.BrowserDeps{}
	watched[0].Screens(d)
	var logged error
	forms := &fakeForms{}
	open := reg.opener(forms, &d, func(args ...any) {
		for _, a := range args {
			if err, ok := a.(error); ok {
				logged = err
			}
		}
	})
	if c := open("booking", nil, nil, nil); c != nil || forms.got != nil {
		t.Error("nothing opens for a module that does not create records")
	}
	if !errors.Is(logged, ErrNoCreationForm) {
		t.Errorf("the mistake is logged as ErrNoCreationForm, got %v", logged)
	}
}

// OpenRecord opens the same screen's form on the record id the other screen knows (ARCHITECTURE D98).
func TestOpenRecord_OpensTheModuleFormOnTheRecord(t *testing.T) {
	reg := &moduleScreens{}
	watched := reg.watch([]Module{{Name: "client_directory", Screens: func(view.BrowserDeps) []view.Screen {
		return []view.Screen{{ID: "patients", Presenter: savingPresenter{name: "patients"}}}
	}}})
	d := view.BrowserDeps{}
	watched[0].Screens(d)
	forms := &fakeForms{}
	reg.recordOpener(forms, &d, func(...any) { t.Error("nothing should be logged") })("client_directory", "p7", func(view.RecordResult) {}, func() {})
	if forms.got == nil || forms.got.ID != "p7" || len(forms.got.Start) != 0 {
		t.Fatalf("the form opens on record p7 with no start fields, got %#v", forms.got)
	}
	if p, ok := forms.got.Presenter.(savingPresenter); !ok || p.name != "patients" {
		t.Errorf("the form is the module's screen, got %#v", forms.got.Presenter)
	}
}
