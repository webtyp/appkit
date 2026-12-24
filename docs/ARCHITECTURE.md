# webtyp/appkit Architecture

## 1. Overview in One Minute

`appkit` is the application kit: the app hands it the list of its modules and the concrete pieces it chose, and it builds the app for the server, the Worker and the browser. It owns no driver, transport, id generator, broker or HTTP server, and no layout: it asks for them by contract (`storage.Conn`, `appkit.API`, `appkit.Agents`, `events.Broker`, `view.Layout`).

```mermaid
flowchart TD
    App["App<br/>(what it is, the modules once)"] --> Build["backend.Build(App, Backend, Server, dsn, schema)"]
    App --> Run["browser.Run(App, Browser, layout)"]
    Build --> Modules["modules in App.Modules order<br/>(backend.Module.Build)"]
    Modules --> SignIn["sign-in: auth + rbac + access"]
    SignIn --> Built["Built{Authn, Authorize, Policy}"]
    Built --> Mount["Built.Mount(router)"]
    Mount --> API["Backend.API<br/>(rpc.JSON{})"]
    Mount --> Agents["Backend.Agents<br/>(mcp.Tools{})"]
    Run --> Session["NewSession<br/>(view.Session)"] --> Layout["view.Layout.Show"]
```

## 2. Files

**Why three packages:** the import graph decides what enters each binary (`appkit` shared, `appkit/backend` server/Worker, `appkit/browser` browser), without any `browser`/`!browser` build tag.

| File | Package / Tag | Responsibility |
|---|---|---|
| [`app.go`](../app.go) | `appkit` | `App`, shared errors |
| [`backend/backend.go`](../backend/backend.go) | `appkit/backend` | `Backend` (`SignIn` lists `auth.Mode` values), `Module`, `Server`, `API`, `Agents`, `Parts`, `Deps`, `FindBuiltModule` |
| [`backend/build.go`](../backend/build.go) | `appkit/backend` | `Build`, `Built.Mount`, `BuildModules`, leftovers check, every stored entity has a migrated table (`checkTables`, `ErrNoTable`) |
| [`backend/signin.go`](../backend/signin.go) | `appkit/backend` | The sign-in by trusted IP: users, roles, first administrator, rate limit |
| [`backend/external_calls.go`](../backend/external_calls.go) | `appkit/backend` | Queue adapter, runner and background executor |
| [`browser/browser.go`](../browser/browser.go) | `appkit/browser` | `Browser`, `Module`, `Run`, `NewSession`, `Screens` |
| [`browser/signin.go`](../browser/signin.go) | `appkit/browser` | Login and first-setup screens, users and roles administration |
| [`render_ssr.go`](../render_ssr.go) | `appkit` (`!wasm`) | `App.RenderHTML` |

## 3. Flows

### Build and Mount

1. `Build` checks what the app declared (log, broker, API, ids, one part per listed module and no part for an unlisted one), opens the database, builds each module in `App.Modules` order and adds the `Parts` a module offers.
2. With `Backend.SignIn` it builds `authority`, `access` and `rbac` **after** the modules, so the optional staff register is found among the built ones; without it every operation is denied and the log says so.
3. `DefaultGrants` are ensured on `rbac.RoleAuthenticated`; the external-calls queue is created and its executor started when a module declares calls.
4. The `main` creates the HTTP server with `built.Authn/Authorize/Policy` and calls `built.Mount`: `Backend.API` publishes the operations (and checks every `Backend.Public` action is offered), `Backend.Agents` the allowed tools, then the extra mounts (dev tools) and `Backend.Routes`.

### Uploaded Files (A6.12, P73)

`Build` receives `Locations{Database, Files}`, both read by the generated `main` from the environment (`DATABASE_URL`, `FILES_LOCATION`). A non-empty `Files` must name a folder that exists (a typo never creates one): `Build` opens it as `disk.Files` and gives it to `crud.SetDefaultFiles`, the same way the queue reaches `crud.SetDefaultQueue`. A module never names a files store; an entity with a file field (`input.ImageFile`…) refuses to mount without one, naming `FILES_LOCATION`. `r2://<bucket>` answers `ErrFilesR2NotBuilt` until the server-side R2 client exists; in a Worker the bucket comes from its binding.

### External Calls (D58)

`appkit` is the composition root that resolves the import cycle between `crud` and `externalcalls`: `Build` creates the queue on `d.DB`, `NewCallQueue` adapts it to `crud.CallQueue` and registers it with `crud.SetDefaultQueue`, `NewCallRunner` maps `(module, entity, call)` to the declared `model.ExternalCallDefinition`, and `StartCallExecutor` runs pending calls and settles expired `WaitForReply` ones as `failed`.

### Offline modules

The server wraps the database in a change log of the offline tables and serves `dbsync`; every app answers a repeated write once. The browser opens one database per person, builds offline modules (`Offline func(d browser.OfflineDeps)`) in `App.Modules` order so each finds the ones before it with `d.Module(name)`, splits operations between device (only `LocalScreens: true`) and server (the zero value lends data only), opens offline the same day, renews and forgets the permit, and delivers the other people's queues on open.

`Session.Sync` carries the device's state to the layout; closing with changes waiting asks first; an offline start shows the screens (`ServerDown` only when nobody may open offline). Signing out closes the device's `dbsync` client; anything left queued is delivered on the next open (`deliverOthers`).

### Browser

`NewSession` checks the parts (`Browser.Modules`), makes the ids, wraps `Browser.Caller` in `view.NewRecords()` so every screen shares one record cache, and collects the screens in `App.Modules` order (the users and roles administration first when there is a sign-in) — or, when the app sets `Browser.Menu`, in its `MenuGroup`s in the order written (a screen unknown, repeated or left out is an error at start) and the entry screens.

## 4. Boundaries

- **Only the app imports appkit; appkit picks no concrete.** Its browser files import no server code (`TestBrowserBuild_AppkitImportsNoServerCode`).
- **Closed by default:** without sign-in `Authorize` is `DenyAll` and logs each denial; public actions are declared in `Backend.Public`.
- **Decoupled layout:** there is one panel layout, `layout/app` (ARCHITECTURE D97), and the generated `web/browser/main.go` hands it in; `appkit` never imports `webtyp.com/layout` and sees it only through `view.Layout`, so `appkit` builds and tests without the chassis.
- **Forms of another module:** when the layout draws forms (`view.RecordForms`), `Run` fills `BrowserDeps.OpenForm` (create, with start fields) and `OpenRecord` (edit the record id) with the form of the module's screen that saves. `Browser.OffMenu` lists screens that exist without being drawn in the menu, so a screen reached only through those forms (patients, from the booking) needs no menu entry; a screen in neither `Menu` nor `OffMenu`, or in both, stops the app (D96, D98).

## Daily cleanup

At start and once a day thereafter, `appkit` purges expired idempotency records, trims `changelog` deletions older than `keepDeletionsDays` (30 days), and purges `crud.Version` rows older than each table's `KeepVersions`. Failures are logged and retried the next day. On Linux, `Build` also checks `adjtimex` and logs a warning if the server's clock is not kept in step.
