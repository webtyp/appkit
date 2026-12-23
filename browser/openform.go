package browser

import (
	"webtyp.com/dom"
	"webtyp.com/fmt"
	"webtyp.com/view"
)

// moduleScreens keeps the screens each module built, by its Name: BrowserDeps.OpenForm finds the module's form there.
type moduleScreens struct {
	built []builtScreens
}

type builtScreens struct {
	module  string
	screens []view.Screen
}

// watch returns a copy of mods whose Screens also record what they built; the caller's slice is not touched.
func (r *moduleScreens) watch(mods []Module) []Module {
	out := make([]Module, len(mods))
	copy(out, mods)
	for i := range out {
		build := out[i].Screens
		if build == nil {
			continue
		}
		name := out[i].Name
		out[i].Screens = func(d view.BrowserDeps) []view.Screen {
			screens := build(d)
			r.built = append(r.built, builtScreens{module: name, screens: screens})
			return screens
		}
	}
	return out
}

// opener is BrowserDeps.OpenForm over the layout's forms. d is read when the form opens, so it carries the
// permissions of whoever is signed in by then. A module with no screen that creates records is a mistake of the
// caller: it is logged and nothing opens.
func (r *moduleScreens) opener(forms view.RecordForms, d *view.BrowserDeps, log func(...any)) func(string, []fmt.KeyValue, func(view.RecordResult), func()) dom.Component {
	return func(module string, start []fmt.KeyValue, onSaved func(view.RecordResult), onCancel func()) dom.Component {
		return r.open(forms, d, log, module, view.RecordForm{Start: start, OnSaved: onSaved, OnCancel: onCancel})
	}
}

// recordOpener is BrowserDeps.OpenRecord: the same form as opener, on the record id of the module (ARCHITECTURE D98).
func (r *moduleScreens) recordOpener(forms view.RecordForms, d *view.BrowserDeps, log func(...any)) func(string, string, func(view.RecordResult), func()) dom.Component {
	return func(module, id string, onSaved func(view.RecordResult), onCancel func()) dom.Component {
		return r.open(forms, d, log, module, view.RecordForm{ID: id, OnSaved: onSaved, OnCancel: onCancel})
	}
}

// open draws f on the form of the module's screen, with the session's ids, permissions and documents.
func (r *moduleScreens) open(forms view.RecordForms, d *view.BrowserDeps, log func(...any), module string, f view.RecordForm) dom.Component {
	p := r.creator(module)
	if p == nil {
		log("appkit:", fmt.ErrType(fmt.Err(module), ErrNoCreationForm))
		return nil
	}
	f.Presenter, f.IDs, f.Can, f.Documents = p, d.IDs, d.Can, d.Documents
	return forms.NewRecordForm(f)
}

// creator is the presenter of the module's last built screen that saves new records, searched in menu order.
func (r *moduleScreens) creator(module string) view.Presenter {
	for i := len(r.built) - 1; i >= 0; i-- { // the screens built last are the ones on the page now
		if r.built[i].module == module {
			return saverIn(r.built[i].screens)
		}
	}
	return nil
}

func saverIn(screens []view.Screen) view.Presenter {
	for _, s := range screens {
		if s.Presenter != nil {
			if _, ok := s.Presenter.(view.Saver); ok {
				return s.Presenter
			}
		}
		if p := saverIn(s.Children); p != nil {
			return p
		}
	}
	return nil
}
