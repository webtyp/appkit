// Package frontend is what only a browser gives appkit: the app passes Device{} as browser.Browser.Device.
package frontend

import (
	"syscall/js"

	"webtyp.com/appkit/browser"
	permit "webtyp.com/auth/devicepermit/frontend"
	sync "webtyp.com/dbsync/frontend"
	"webtyp.com/events"
	keyringbrowser "webtyp.com/keyring/browser"
	"webtyp.com/sse"
	ssefrontend "webtyp.com/sse/frontend"
)

// Device is the browser's tab lock, storage request, change stream and delivery permit.
type Device struct {
	sync.TabLock
	sync.Persister
}

var _ browser.Device = Device{}

// Listen calls onMessage on every frame the server sends on path; it reconnects on its own.
func (Device) Listen(path string, onMessage func()) {
	stream := ssefrontend.NewClient(&sse.ClientConfig{Endpoint: path, RetryInterval: 1000, MaxRetryDelay: 30000})
	stream.OnMessage(func(*sse.SSEMessage) { onMessage() })
	stream.Connect()
}

// Notices opens the signed-in user's notices stream at path; it reconnects on its own.
func (Device) Notices(path string) events.Subscriber {
	stream := ssefrontend.NewClient(&sse.ClientConfig{Endpoint: path, RetryInterval: 1000, MaxRetryDelay: 30000})
	stream.Connect()
	return ssefrontend.Subscriber{Client: stream}
}

// Renew is devicepermit's Renew.
func (Device) Renew(origin, userID, day string, done func(err error)) { permit.Renew(origin, userID, day, done) }

// Forget is devicepermit's Forget.
func (Device) Forget(userID string, done func(err error)) { permit.Forget(userID, done) }

// Sign signs one request with userID's key, dated today (the installation's date now).
func (Device) Sign(userID, today, method, path, query, key string, body []byte, done func(header, value string, err error)) {
	permit.Signer{UserID: userID, Today: func() string { return today }}.Sign(method, path, query, key, body, done)
}

// DestroySealer deletes userID's local encryption key from the browser (S2/D20).
func (Device) DestroySealer(name string) error {
	return keyringbrowser.DestroySealer(name)
}

// WarnOnLeave asks the browser to confirm closing or reloading the page while pending() is true (D11).
func (Device) WarnOnLeave(pending func() bool) {
	js.Global().Call("addEventListener", "beforeunload", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if pending() {
			args[0].Call("preventDefault")
			args[0].Set("returnValue", "") // older Chrome and Edge ask only when it is set
		}
		return nil
	}))
}
