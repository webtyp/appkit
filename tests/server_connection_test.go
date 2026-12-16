package tests

import (
	"testing"

	"webtyp.com/auth/me"
	"webtyp.com/events"
	"webtyp.com/view"
)

type serverLinkNotices struct {
	connected bool
}

func (n *serverLinkNotices) Subscribe(string, events.Handler) events.Subscription {
	return serverLinkSub{}
}
func (n *serverLinkNotices) IsConnected() bool             { return n.connected }
func (n *serverLinkNotices) OnConnectionChange(func(bool)) {}

type serverLinkSub struct{}

func (serverLinkSub) Cancel() {}

type serverLinkDevice struct {
	fakePasskeyDevice
	notices *serverLinkNotices
}

func (d serverLinkDevice) Notices(string) events.Subscriber { return d.notices }

func TestSession_ServerLinkFromNotices(t *testing.T) {
	app, b := browserKit()
	b.SignIn = []view.EntryScreen{fakeScreen(true)}
	notices := &serverLinkNotices{connected: true}
	b.Device = serverLinkDevice{notices: notices}
	b.Caller = meCaller{who: &me.Me{Id: "u1", Name: "Ana"}}

	s, err := newSession(app, b)
	if err != nil {
		t.Fatal(err)
	}
	if s.ServerConnection == nil {
		t.Fatal("Session.ServerConnection is nil, want link from Notices")
	}
	if !s.ServerConnection.IsConnected() {
		t.Fatal("IsConnected() = false, want true")
	}
	notices.connected = false
	if s.ServerConnection.IsConnected() {
		t.Fatal("IsConnected() = true after disconnect, want false")
	}
}
