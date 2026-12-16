package tests

import (
	"testing"

	"webtyp.com/appkit/backend"
	"webtyp.com/appkit/browser"
	"webtyp.com/auth/me"
	"webtyp.com/ddl"
	"webtyp.com/model"
	"webtyp.com/orm"
	"webtyp.com/schedule"
	"webtyp.com/storage"
	"webtyp.com/storage/mem"
	"webtyp.com/time"
	"webtyp.com/view"
)

type scheduledMod struct {
	fakeOps
	runs *int
}

func (m scheduledMod) Tasks() []schedule.Task {
	return []schedule.Task{
		{
			Name: "ping",
			When: schedule.Cron("* * * * *"),
			Run: func(time.Unix) error {
				*m.runs++
				return nil
			},
		},
	}
}

func TestServerSchedule_RunsModuleTasks(t *testing.T) {
	conn := mem.New()
	db := orm.New(conn)
	if err := db.Create(&schedule.ScheduledTask{
		Name:      "fake.ping",
		LastRunAt: time.NowUnix() - 2*time.Minute,
	}); err != nil {
		t.Fatal(err)
	}

	runs := 0
	p := part("fake", returns(scheduledMod{runs: &runs}))
	app, b, s := kit(p)
	s.Database = func(string) (storage.Conn, error) { return conn, nil }
	if _, err := backend.Build(app, b, s, backend.Locations{Database: "mem"}, ddl.Schema{}); err != nil {
		t.Fatal(err)
	}
	if runs != 1 {
		t.Fatalf("server scheduled task runs = %d, want 1", runs)
	}
}

type scheduleStubDevice struct {
	fakePasskeyDevice
	conn storage.Conn
}

func (d scheduleStubDevice) TryLock(string) (bool, error) { return true, nil }
func (d scheduleStubDevice) OpenLocal(string, ...model.Model) (storage.Conn, error) {
	return d.conn, nil
}
func (d scheduleStubDevice) DestroyLocal(string) error { return nil }

func TestBrowserSchedule_RunsOnlyWithSession(t *testing.T) {
	runCase := func(signedIn bool) int {
		conn := mem.New()
		db := orm.New(conn)
		if err := db.Create(&schedule.ScheduledTask{
			Name:      "m1.sync",
			LastRunAt: time.NowUnix() - 2*time.Minute,
		}); err != nil {
			t.Fatal(err)
		}

		runs := 0
		app, b := browserKit(browser.Module{
			Name:    "m1",
			Screens: screensOf("s1"),
			Tasks: func(view.BrowserDeps) []schedule.Task {
				return []schedule.Task{
					{
						Name: "sync",
						When: schedule.Cron("* * * * *"),
						Run: func(time.Unix) error {
							runs++
							return nil
						},
					},
				}
			},
		})
		if signedIn {
			b.Caller = meCaller{who: &me.Me{Id: "u1", Name: "Alice"}}
		} else {
			b.Caller = meCaller{}
		}
		b.SignIn = []view.EntryScreen{fakeScreen(true)}
		b.Device = scheduleStubDevice{conn: conn}

		s, err := newSession(app, b)
		if err != nil {
			t.Fatal(err)
		}
		if s.SignOut != nil {
			s.SignOut()
		}
		return runs
	}

	if got := runCase(false); got != 0 {
		t.Fatalf("without session: runs = %d, want 0", got)
	}
	if got := runCase(true); got != 1 {
		t.Fatalf("with session: runs = %d, want 1", got)
	}
}
