//go:build wasm

package backend

import (
	"webtyp.com/crud"
	"webtyp.com/dbsync"
	"webtyp.com/events"
	"webtyp.com/router"
)

// userNotices: a Worker answers one request and holds no stream, so it has no notices (Deps.Notices stays nil).
func userNotices() (Notifier, router.APIModule) { return nil, nil }

func bridgeEntityNotices(events.Subscriber, Notifier, []crud.Module) {}

func syncEvents() dbsync.EventStream { return nil }
