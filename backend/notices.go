//go:build !wasm

package backend

import (
	"webtyp.com/appkit"
	"webtyp.com/crud"
	"webtyp.com/dbsync"
	"webtyp.com/events"
	"webtyp.com/model"
	"webtyp.com/router"
	"webtyp.com/sse"
	ssebackend "webtyp.com/sse/backend"
)

// allNotifier is the broadcast capability of sse.UserNotices: sends a data-less topic to every signed-in browser.
type allNotifier interface {
	NotifyAll(topic string)
}

// userNotices is the native server's notices stream at appkit.NoticesPath: the notifier modules get and the route
// Mount publishes.
func userNotices() (Notifier, router.APIModule) {
	n := ssebackend.NewUserNotices(appkit.NoticesPath)
	return n, n
}

type headChannel struct{}

func (headChannel) ResolveChannels(router.Context) ([]string, error) {
	return []string{dbsync.HeadChannel}, nil
}

func syncEvents() dbsync.EventStream {
	return ssebackend.NewServer(&sse.ServerConfig{
		Path:            dbsync.EventsPath,
		Access:          model.AccessAuthenticated,
		ChannelProvider: headChannel{},
	})
}

// bridgeEntityNotices forwards every crud Create/Update/Delete event on sub to a data-less NotifyAll notice
// ("records.<entity>.changed") so open screens in other sessions reload through their normal authorized caller.
func bridgeEntityNotices(sub events.Subscriber, notices Notifier, ops []crud.Module) {
	if sub == nil || notices == nil {
		return
	}
	all, ok := notices.(allNotifier)
	if !ok {
		return
	}
	actions := []model.Action{model.Create, model.Update, model.Delete}
	for _, mod := range ops {
		def := mod.Definition()
		for _, e := range def.Entities {
			entity := e.Name
			if entity == "" {
				continue
			}
			noticeTopic := crud.EntityChangedTopic(entity)
			for _, act := range actions {
				if e.Allow&act == 0 {
					continue
				}
				t := crud.Topic(def.Name, entity, act)
				if t == "" {
					continue
				}
				nt := noticeTopic
				sub.Subscribe(t, func(events.Event) { all.NotifyAll(nt) })
			}
		}
	}
}
