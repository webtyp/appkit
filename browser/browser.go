package browser

import (
	"errors"

	accessui "webtyp.com/access/ui"
	"webtyp.com/auth/me"
	"webtyp.com/document"
	"webtyp.com/dom"

	"webtyp.com/appkit"
	"webtyp.com/crud"
	"webtyp.com/fmt"
	"webtyp.com/lang"
	"webtyp.com/model"
	"webtyp.com/preferences"
	"webtyp.com/preferences/mine"
	"webtyp.com/router"
	"webtyp.com/schedule"
	"webtyp.com/storage"
	"webtyp.com/time"
	"webtyp.com/view"
)

var (
	ErrNoCaller           = errors.New("appkit: Browser.Caller is nil — give it the connection to the server (rpc.NewCaller(\"\"))")
	ErrNoBrowserIDs       = errors.New("appkit: Browser.NewIDs is nil — give it the id generator (unixid.NewUnixID)")
	ErrNoBrowserPart      = errors.New("appkit: a module of App.Modules has no part in Browser.Modules — add one with the module's Name (Screens may be nil)")
	ErrUnlistedScreens    = errors.New("appkit: Browser.Modules names a module that is not in App.Modules — list it there")
	ErrNoCreationForm     = errors.New("appkit: OpenForm names a module with no screen that creates records — give the module a menu screen whose presenter saves")
	ErrOffMenuWithoutMenu = errors.New("appkit: Browser.OffMenu needs Browser.Menu — without groups every screen is shown")
)

// Browser is what runs in the browser: how it talks to the server, how it makes ids and each module's screens.
//
//	var Browser = browser.Browser{Caller: rpc.NewCaller(""), NewIDs: newIDs, Modules: []browser.Module{{Name: catalog.Definition.Name, Screens: catalogui.Screens}}}
type Browser struct {
	Caller          router.Caller                              // how the browser talks to the server
	NewIDs          func() (model.IDGenerator, error)          // how ids are created in the browser
	Modules         []Module                                   // the screens of each module of App.Modules, found by Name
	Menu            []MenuGroup                                // optional: the menu's groups and the order of their screens; nil = one group per module
	OffMenu         []string                                   // optional, with Menu: screens that exist but are not shown in the menu; other screens still open their forms (BrowserDeps.OpenForm, OpenRecord)
	SignIn          []view.EntryScreen                         // the entry screen of each Backend.SignIn mode that has one, from its own package (trustedipentry.Screen)
	SecondFactor    func(d view.BrowserDeps) view.SecondFactor // optional: builds the second factor over the screen deps (passkeyentry.SecondFactor)
	DocumentEngines []document.Engine                          // optional: printable document engines registered once for all modules (e.g. pdffrontend.NewEngine(), printhtml.NewEngine())
	Device          Device                                     // what only a browser has (appkit/frontend.Device{}): tab lock, storage request, change stream, delivery permit (D14, D17); required when a module works offline
}

// Module is the screens of one module. Name is the module's Definition.Name; Screens nil = a module with no screen.
// A module that works offline (D1) also gives Offline, the module built over the device's database, and Tables and Daily,
// the same factories as its server rules (dbsync.Rule.Model); both or neither. Offline modules are built in App.Modules
// order: each one finds the ones before it with OfflineDeps.Module.
type Module struct {
	Name    string
	Screens func(d view.BrowserDeps) []view.Screen
	Offline func(d OfflineDeps) (crud.Module, error)
	Tables  []func() model.Model
	// LocalScreens sends the module's screens to the device's copy (D26): they read and write there and work without
	// the server. false = the module is built on the device only to lend data to the offline modules after it; its
	// screens keep using the server. Needs Offline.
	LocalScreens bool
	// Daily are tables the device keeps like Tables, and copies again on the first sync of each day (D21): their rows
	// leave the person's scope with the passing of time (today's agenda, its patients). A table goes in Tables or in
	// Daily, never both.
	Daily []func() model.Model
	// Tasks is periodic work of this module while the page is open; runs in the tab that owns the device.
	Tasks func(d view.BrowserDeps) []schedule.Task
}

// Run is the whole body of an app's web/browser/main.go: it builds the session and gives it to the layout the
// app chose; it never returns.
//
//	func main() { browser.Run(config.App, config.Browser, layoutapp.New(devtools.Menu())) }
func Run(app appkit.App, b Browser, layout view.Layout) {
	forms, _ := layout.(view.RecordForms) // the framework's layout draws forms: BrowserDeps.OpenForm works (D96)
	newSession(app, b, forms, func(session view.Session, err error) {
		if err != nil {
			app.Log("appkit:", err) // App.Log is required (ErrNoLog), so this never panics
			layout.Show(view.Session{Name: app.Name, Log: app.Log, Blocked: view.CouldNotStart})
			return
		}
		layout.Show(session)
	})
	select {}
}

// NewSession builds what a layout draws and hands it to done: the app's name, the connection to the server, the zone,
// the menu screens, who is signed in, the entry screens of Browser.SignIn open at this door, and how to sign out. It
// never names a mode, a route or an operation: each screen comes from the mode's own browser package
// (view.EntryScreen) and auth/me reads who is signed in (D75). It never waits for the server: done runs when the
// last answer arrives.
//
//	browser.NewSession(config.App, config.Browser, func(s view.Session, err error) { … })
func NewSession(app appkit.App, b Browser, done func(view.Session, error)) {
	newSession(app, b, nil, done)
}

// newSession is NewSession with the layout's forms: with them, BrowserDeps.OpenForm opens another module's creation form.
func newSession(app appkit.App, b Browser, forms view.RecordForms, done func(view.Session, error)) {
	d, err := browserDeps(app, b)
	if err != nil {
		done(view.Session{}, err)
		return
	}
	if forms != nil {
		reg := &moduleScreens{}
		b.Modules = reg.watch(b.Modules)
		d.OpenForm = reg.opener(forms, &d, app.Log)
		d.OpenRecord = reg.recordOpener(forms, &d, app.Log)
	}
	names, tables, err := offlineModules(b)
	if err != nil {
		done(view.Session{}, err)
		return
	}

	applyLanguage(app.Log)
	shared := view.NewRecords() // one page of records: what one saves the others see
	d.Caller = shared.Caller(b.Caller)
	if b.SecondFactor != nil {
		d.SecondFactor = b.SecondFactor(d)
	}
	s := view.Session{Name: app.Name, Caller: b.Caller, Zone: d.Zone, SecondFactor: d.SecondFactor, Log: app.Log}
	if len(b.SignIn) == 0 {
		s.Screens, err = Screens(app, b, d)
		done(s, err)
		return
	}
	signedIn := "" // who is signed in, once known: signing out forgets their key and their day
	var schedRunner *schedule.Runner
	var schedConn storage.Conn
	s.SignOut = func() {
		if schedRunner != nil {
			schedRunner.Stop()
		}
		if schedConn != nil {
			if c, ok := schedConn.(interface{ Close() error }); ok {
				_ = c.Close()
			}
		}
		device, _ := s.Sync.(deviceSync) // the zero deviceSync (nil client) when this session never opened the device
		signOut(app, b, signedIn, device)
	}
	s.IdleSeconds = sessionIdleSeconds
	s.KeepAlive = func() {
		me.Read(b.Caller, func(me.Me, bool, error) {})
	}
	enter := func(who me.Me) { // the screens of a signed-in person, on the device when modules work offline
		signedIn = who.Id
		s.User = view.User{ID: who.Id, Name: who.Name, Avatar: who.Avatar, Grants: who.GrantList()}
		d.Can = s.User.Can // the screens offer only what this person may do, with the server's rule
	}
	me.Read(b.Caller, func(who me.Me, ok bool, err error) {
		switch {
		case err != nil: // no server: open offline if this person signed in here today (D5)
			if earlier, ok := signedInEarlierToday(d.Zone); ok && len(names) > 0 {
				enter(earlier)
				withDevice(app, b, &d, &s, shared, earlier.Id, names, tables, false, func(local storage.Conn, err error) {
					if err != nil {
						done(s, err)
						return
					}
					schedRunner, schedConn, err = startBrowserSchedule(app, b, d, local)
					if err != nil {
						done(s, err)
						return
					}
					s.Screens, err = Screens(app, b, d)
					done(s, err)
				})
				return
			}
			s.Blocked = view.ServerDidNotAnswer // nobody may open offline: the layout says the server did not answer
			s.Screens, err = Screens(app, b, d)
			done(s, err)
			return
		case ok:
			enter(who)
			earlier, sameDay := signedInEarlierToday(d.Zone)
			newDay := len(names) > 0 && isOfflinePerson(who.Id) && (!sameDay || earlier.Id != who.Id)
			if err := rememberToday(d.Zone, who); err != nil {
				app.Log("appkit:", err)
			}
			if len(names) > 0 {
				deliverOthers(app, b, tables, who.Id)
			}
			renewPermit(app, b, who.Id, d.Zone, len(names) > 0, func() {
				loadPreferences(app, b.Caller, who.Id, func() {
					if b.Device != nil {
						d.Notices = b.Device.Notices(appkit.NoticesPath) // only a signed-in user has notices: the screens are built after, with them
						if conn, ok := d.Notices.(view.ServerConnection); ok {
							s.ServerConnection = conn
						}
					}
					s.Notices = d.Notices
					withDevice(app, b, &d, &s, shared, who.Id, names, tables, newDay, func(local storage.Conn, err error) {
						if err != nil {
							done(s, err)
							return
						}
						schedRunner, schedConn, err = startBrowserSchedule(app, b, d, local)
						if err != nil {
							done(s, err)
							return
						}
						s.Screens, err = Screens(app, b, d)
						done(s, err)
					})
				})
			})
			return
		}
		if err := signedInToday.Forget(); err != nil { // nobody is signed in: nobody opens offline today
			app.Log("appkit:", err)
		}
		if len(names) > 0 {
			deliverOthers(app, b, tables, "")
		}
		s.Screens, err = Screens(app, b, d)
		if err != nil {
			done(s, err)
			return
		}
		addEntries(s, d, b.SignIn, done)
	})
}

// applyLanguage opens the page in the language its person chose (preferences.Language), before anything is drawn;
// a language the page no longer offers is forgotten and the app's own applies.
func applyLanguage(log func(...any)) {
	code, ok := preferences.Language.Get()
	if !ok {
		return
	}
	if err := lang.ChooseLanguage(code); err != nil {
		log("appkit:", err)
		if err := preferences.Language.Forget(); err != nil {
			log("appkit:", err)
		}
	}
}

// loadPreferences brings the signed-in person's choices to this browser and sends theirs to the server from now on,
// then calls next. When their language is not the one the page opened in, the page reloads once in theirs. A server
// that cannot answer leaves the browser's copy as it was: the page still opens.
func loadPreferences(app appkit.App, caller router.Caller, userID string, next func()) {
	preferences.SaveWith(mine.Saver(caller, userID, app.Log))
	mine.Read(caller, func(saved []preferences.Saved, err error) {
		if err != nil {
			app.Log("appkit:", err)
			next()
			return
		}
		before, _ := preferences.Language.Get()
		if err := preferences.Fill(saved); err != nil {
			app.Log("appkit:", err)
		}
		if after, _ := preferences.Language.Get(); after != before {
			dom.Navigate("") // their language: every text is drawn again
			return
		}
		next()
	})
}

// addEntries asks each sign-in screen in order whether it is open at this door, adds the open ones to s and then
// calls done; a screen that cannot answer marks the server down.
func addEntries(s view.Session, d view.BrowserDeps, screens []view.EntryScreen, done func(view.Session, error)) {
	if len(screens) == 0 {
		done(s, nil)
		return
	}
	screens[0](d, func(entry view.Entry, open bool, err error) {
		if err != nil {
			s.Blocked = view.ServerDidNotAnswer
			done(s, nil)
			return
		}
		if open {
			s.Entries = append(s.Entries, entry)
		}
		addEntries(s, d, screens[1:], done)
	})
}

// sessionIdleSeconds locks an idle session.
const sessionIdleSeconds = 30 * 60

// signInMenu is the administration of users and roles the sign-in brings to the menu; none without sign-in.
func signInMenu(b Browser, d view.BrowserDeps) []view.Screen {
	if len(b.SignIn) == 0 {
		return nil
	}
	return accessui.ScreensWithSecondFactor(d.Caller, d.SecondFactor)
}

// Screens are the menu's screens: with Browser.Menu, its groups in the order written; without it, the module
// administration of the sign-in first when the app has one, then each module's in App.Modules order (the first one
// opens first). A Menu that lists an unknown or repeated screen, or leaves one out of Menu and OffMenu, is an error.
func Screens(app appkit.App, b Browser, d view.BrowserDeps) ([]view.Screen, error) {
	out := signInMenu(b, d)
	for _, def := range app.Modules {
		for _, m := range b.Modules {
			if m.Name == def.Name && m.Screens != nil {
				out = append(out, m.Screens(d)...)
			}
		}
	}
	if err := d.Documents.Err(); err != nil {
		return nil, err
	}
	if b.Menu != nil {
		return groupMenu(out, b.Menu, b.OffMenu)
	}
	if len(b.OffMenu) > 0 {
		return nil, ErrOffMenuWithoutMenu
	}
	return out, nil
}

func browserDeps(app appkit.App, b Browser) (view.BrowserDeps, error) {
	if app.Log == nil {
		return view.BrowserDeps{}, appkit.ErrNoLog
	}
	if b.Caller == nil {
		return view.BrowserDeps{}, ErrNoCaller
	}
	if b.NewIDs == nil {
		return view.BrowserDeps{}, ErrNoBrowserIDs
	}
	if (len(b.SignIn) > 0 || b.SecondFactor != nil) && b.Device == nil {
		return view.BrowserDeps{}, ErrNoDevice
	}
	for _, def := range app.Modules {
		found := false
		for _, m := range b.Modules {
			if m.Name == def.Name {
				found = true
			}
		}
		if !found {
			return view.BrowserDeps{}, fmt.ErrType(fmt.Err(def.Name), ErrNoBrowserPart)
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
			return view.BrowserDeps{}, fmt.ErrType(fmt.Err(m.Name), ErrUnlistedScreens)
		}
	}
	ids, err := b.NewIDs()
	if err != nil {
		return view.BrowserDeps{}, err
	}
	zone, err := time.LoadZone(app.Timezone)
	if err != nil {
		return view.BrowserDeps{}, appkit.ErrNoTimezone
	}
	return view.BrowserDeps{Caller: b.Caller, Zone: zone, Countries: app.Countries, IDs: ids, Documents: document.NewCatalog(document.Letterhead{}, b.DocumentEngines...), Device: b.Device}, nil
}
