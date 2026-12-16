package tests

import (
	"errors"
	"testing"
	"time"

	"webtyp.com/appkit"
	"webtyp.com/appkit/browser"
	"webtyp.com/events"
	"webtyp.com/model"
	"webtyp.com/router"
	"webtyp.com/storage"
	"webtyp.com/view"
	"webtyp.com/webauthn"
)

type fakePasskeyCeremonies struct{ id string }

func (fakePasskeyCeremonies) Create(webauthn.CreateOptions) (*webauthn.Credential, error) {
	return nil, nil
}
func (fakePasskeyCeremonies) Get(webauthn.GetOptions) (*webauthn.Assertion, error) {
	return nil, nil
}

type fakePasskeyDevice struct{ passkeys webauthn.Ceremonies }

func (fakePasskeyDevice) TryLock(string) (bool, error)                { return true, nil }
func (fakePasskeyDevice) Persist() (bool, error)                        { return true, nil }
func (fakePasskeyDevice) Listen(string, func())                         {}
func (fakePasskeyDevice) Notices(string) events.Subscriber              { return nil }
func (fakePasskeyDevice) WarnOnLeave(func() bool)                       {}
func (d fakePasskeyDevice) Passkeys() webauthn.Ceremonies               { return d.passkeys }
func (fakePasskeyDevice) Renew(_, _, _ string, done func(error))        { done(nil) }
func (fakePasskeyDevice) Forget(_ string, done func(error))             { done(nil) }
func (fakePasskeyDevice) Sign(_, _, _, _, _, _ string, _ []byte, done func(string, string, error)) {
	done("", "", nil)
}
func (fakePasskeyDevice) OpenLocal(string, ...model.Model) (storage.Conn, error) {
	return nil, nil
}
func (fakePasskeyDevice) DestroyLocal(string) error { return nil }

type nopCaller struct{}

func (nopCaller) Call(_ router.Operation, _ model.Encodable, _ model.Decodable, done func(error)) {
	if done != nil {
		done(nil)
	}
}
func (nopCaller) Dispatch(_ router.Operation, _ model.Encodable) {}

type stubSecondFactor struct{}

func (stubSecondFactor) Verify(done func(error))         { done(nil) }
func (stubSecondFactor) Enroll(_ string, done func(error)) { done(nil) }

func TestBrowserRequiresDeviceWithSignIn(t *testing.T) {
	app := appkit.App{
		Name:     "test",
		Timezone: "UTC",
		Log:      func(...any) {},
	}
	b := browser.Browser{
		Caller: nopCaller{},
		NewIDs: func() (model.IDGenerator, error) { return &encTestIDs{}, nil },
		SignIn: []view.EntryScreen{func(view.BrowserDeps, func(view.Entry, bool, error)) {}},
	}
	gotErr := make(chan error, 1)
	browser.NewSession(app, b, func(_ view.Session, err error) { gotErr <- err })
	select {
	case err := <-gotErr:
		if !errors.Is(err, browser.ErrNoDevice) {
			t.Fatalf("NewSession without Device error = %v, want %v", err, browser.ErrNoDevice)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("NewSession never answered")
	}
}

func TestSecondFactorReceivesDevicePasskeys(t *testing.T) {
	want := fakePasskeyCeremonies{id: "fake"}
	var got webauthn.Ceremonies
	app := appkit.App{
		Name:     "test",
		Timezone: "UTC",
		Log:      func(...any) {},
	}
	b := browser.Browser{
		Caller: nopCaller{},
		NewIDs: func() (model.IDGenerator, error) { return &encTestIDs{}, nil },
		Device: fakePasskeyDevice{passkeys: want},
		SecondFactor: func(d view.BrowserDeps) view.SecondFactor {
			if p, ok := d.Device.(webauthn.PasskeyDevice); ok {
				got = p.Passkeys()
			}
			return stubSecondFactor{}
		},
	}
	gotErr := make(chan error, 1)
	browser.NewSession(app, b, func(_ view.Session, err error) { gotErr <- err })
	select {
	case err := <-gotErr:
		if err != nil {
			t.Fatalf("NewSession error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("NewSession never answered")
	}
	if got != want {
		t.Fatalf("SecondFactor got passkeys %#v, want %#v", got, want)
	}
}
