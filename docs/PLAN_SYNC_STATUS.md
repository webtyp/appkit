---
PLAN: "feat: appkit gives the layout this device's offline work (view.Session.Sync), warns before closing with changes waiting; the offline start shows the screens"
EXECUTOR: local
REVIEWER: none
---

> Read AGENTS.md at the repo root before any change.
> **Local execution:** when the delivery check passes, mark it 🟢 local in the F3b row of
> `veltylabs/mjosefa-cms/docs/OFFLINE_FIRST_MASTER_PLAN.md` and stop. Never push, tag or publish (skill `master-plan`
> «Local execution»). Keep the local work of other waves.

# appkit — the offline state reaches the layout (offline-first F3b, part 4 of 4)

Master: `veltylabs/mjosefa-cms/docs/OFFLINE_FIRST_MASTER_PLAN.md` (D5, D6, D11). Before: `view/docs/PLAN_SYNC_STATUS.md`
(`view.Sync`, `Session.Sync`), `components/docs/PLAN_STATUS_BUTTON.md`, `layout/docs/PLAN_SYNC_STATUS.md` (the chassis
draws it). `go.mod`: `replace webtyp.com/view => ../view` if not there yet, then `go mod tidy`.

## Why

- **D6** `appkit` opens the device's `dbsync.Client` (`browser/offline.go`, `withDevice`); the layout reads it as
  `view.Sync` through `view.Session.Sync`. Today nothing hands it over: the chassis cannot show the bubble or the tray.
- **D11** Closing or reloading the tab while changes wait only on this device asks the person first. The browser shows
  its own words (a page cannot choose them since 2016); the bubble already says how many wait.
- **D5 defect (F2b):** in `NewSession`, the branch `case err != nil:` sets `s.ServerDown = true` before it opens the app
  offline for the person who signed in here today. `layout/app` draws only «The server did not answer» when
  `ServerDown` is true, so the offline start never shows the screens. `ServerDown` is for the start that cannot open.

## Design gate

1. **Prior art:** `Browser.Device` (F2b: what only a browser has), `dbsync.Client.Status/OnStatus/Rejected/Dismiss`.
2. **Novice-name test:** `Device.WarnOnLeave(pending func() bool)`.
3. **Complexity ledger:** +1 method on `browser.Device` and on `frontend.Device`; 1 unexported adapter.
4. **Where it belongs:** `appkit` composes `dbsync` and the layout's contract; the browser event is `appkit/frontend`'s.
5. **What it deletes:** nothing.

## Stage 1 — the code (apply exactly)

`browser/offline.go`, in `type Device interface`, after `Listen(…)`:

```go
	WarnOnLeave(pending func() bool) // D11: closing or reloading the page asks first while pending() is true
```

`browser/offline.go`, `withDevice` gains the session it fills: the signature becomes

```go
func withDevice(app appkit.App, b Browser, d *view.BrowserDeps, s *view.Session, shared *view.Records, userID string, names []string, tables []func() model.Model, next func(error)) {
```

and after `b.Device.Listen(dbsync.EventsPath, c.Sync) …`:

```go
		b.Device.WarnOnLeave(func() bool { return c.Status().Pending > 0 })
		s.Sync = deviceSync{c: c}
```

The two calls in `browser/browser.go` pass `&s` after `&d`.

Append to `browser/offline.go`:

```go
// deviceSync is the device's dbsync client as the layout reads it (view.Sync, D6).
type deviceSync struct{ c *dbsync.Client }

func (s deviceSync) Status() view.SyncStatus { return syncStatus(s.c.Status()) }

func (s deviceSync) OnStatus(fn func(view.SyncStatus)) {
	s.c.OnStatus(func(st dbsync.Status) { fn(syncStatus(st)) })
}

func (s deviceSync) Refused() ([]view.RefusedWrite, error) {
	refused, err := s.c.Rejected()
	if err != nil {
		return nil, err
	}
	out := make([]view.RefusedWrite, 0, len(refused))
	for _, m := range refused {
		out = append(out, view.RefusedWrite{ID: m.Id, Op: m.Op, Reason: m.Reason, At: m.CreatedAt})
	}
	return out, nil
}

func (s deviceSync) Dismiss(id string) error { return s.c.Dismiss(id) }

func syncStatus(st dbsync.Status) view.SyncStatus {
	return view.SyncStatus{Online: st.Online, Pending: st.Pending, Refused: st.Rejected, LastSync: st.LastSync, Persisted: st.Persisted}
}

var _ view.Sync = deviceSync{}
```

`browser/browser.go`, in `NewSession`, the branch `case err != nil:` — delete its first line `s.ServerDown = true`
and put it before the last two lines of the branch, so the branch reads:

```go
		case err != nil: // no server: open offline if this person signed in here today (D5)
			if earlier, ok := signedInEarlierToday(d.Zone); ok && len(names) > 0 {
				… unchanged …
				return
			}
			s.ServerDown = true // nobody may open offline: the layout says the server did not answer
			s.Screens, err = Screens(app, b, d)
			done(s, err)
			return
```

`frontend/device.go`, imports gain `"syscall/js"`; after `Listen`:

```go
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
```

## Stage 2 — tests

Native tests cannot open a `dbsync.Client` in a browser profile, read `localStorage` or fire `beforeunload`: the
offline start with the chassis, the bubble and the warning are walked end to end by the story H-SYNC-01 (F4), which
starts the app with the server stopped and asserts the screens show. `deviceSync` is a field-by-field copy checked by
the compiler (`var _ view.Sync`). No new test in this plan; `gotest` must stay ✅.

## Stage 3 — documentation

`docs/ARCHITECTURE.md`, section «Offline modules»: one paragraph — `Session.Sync` carries the device's state to the
layout; closing with changes waiting asks first; an offline start shows the screens (`ServerDown` only when nobody
may open offline).

## Delivery check

```bash
go mod tidy && gotest   # in appkit/ ✅ (frontend/ is vetted for the browser)
grep -n "s.ServerDown = true" browser/browser.go   # → one line, after the offline start's if-block
grep -rln "^//go:build" frontend/ browser/offline.go   # → empty
```
