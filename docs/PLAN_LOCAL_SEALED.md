---
PLAN: "fix: la app ya no se queda en «Cargando…» — la base del equipo y su llave se crean y se destruyen juntas, y un arranque fallido se muestra (S2/D20)"
EXECUTOR: local
REVIEWER: none
---

> Leer AGENTS.md en la raíz de cada repo antes de cambiar algo.
> **Ejecución local:** al pasar la verificación final, marcar el paso 30 `✅ local` en
> `webtyp/docs/EXECUTION_ORDER_MASTER_PLAN.md` y detenerse. Nunca push, tag ni publicar. Respetar el trabajo local de
> otras olas: nunca `git stash`, `git reset`, `git restore` ni `git checkout -- <archivo>`; nunca escribir hashes a
> mano en `go.mod`/`go.sum`. No preguntar a mitad de camino: lo que falle va a «Bloqueos» del master.

# La base del equipo y su llave, juntas

Repos, en este orden: `webtyp/keyring`, `webtyp/indexdb`, `webtyp/view`, `webtyp/layout`, `webtyp/appkit`,
`webtyp/appkitc`, `webtyp/app` (solo reinstalar `webtyp`), `veltylabs/mjosefa-cms`.

## Tools

```bash
go install webtyp.com/devflow/cmd/gotest@latest
go install webtyp.com/lang/cmd/langc@latest
export PATH="$PATH:$(go env GOPATH)/bin"
```

## Por qué (medido el 2026-12-15 en vivo, `mjosefa-cms`)

- La página queda en «Loading…» para siempre. Consola: `appkit: keyring: the value was not sealed by this sealer, or
  its key was destroyed`; sin errores JS; red normal. IndexedDB `mjosefa-cms-1789255672822246364` tenía filas
  cifradas (`client` 1, `medical_history` 2, `outbox_mutation` 2) y `webtyp-keyring` una llave `sealer\0<ese nombre>`
  que no las abre.
- **Causa 1 — la llave se destruye y la base queda.** `appkit/browser/offline.go:383` (`deliverAndDestroyIfEmpty`)
  destruye la llave y `offline.go:145-151` vuelve a abrir **la misma** base: `keyringbrowser.OpenSealer` crea una
  llave nueva y `columncipher` ya no puede leer lo que la vieja cifró. Pasa en cada «día nuevo» o cuando otra persona
  entró antes en el equipo (`newDay`, `browser.go:139`). `signOut` (`offline.go:286`) deja el mismo estado para el
  próximo ingreso. El doble de pruebas (`tests/local_encryption_test.go:182`) cuenta destrucciones pero nadie vuelve a
  abrir después: el hueco no se vio.
- **Causa 2 — una lectura fallida se toma como «no hay llave».** `keyring/browser/db.go:186` devuelve `ErrNotFound`
  también cuando la lectura falla; `OpenSealer` (`sealer.go:45`) y `ensureKeys` (`keys.go:17`) crean entonces una
  llave nueva sin avisar: todo lo cifrado antes queda ilegible.
- **Causa 3 — el arranque fallido no se ve.** `browser.Run` (`browser.go:71-75`) solo escribe el error en la consola
  y nunca llama a `layout.Show`: la persona ve «Loading…» sin fin.

**Hueco que se cierra (bug-fix-flow §2):** hoy el equipo ofrece «destruir la llave» sin la base (`DestroySealer`) y
la app arma la base por su cuenta (`Browser.Local`). Tras este plan **solo existen `Device.OpenLocal` y
`Device.DestroyLocal`**: no se puede destruir una sin la otra, y abrir sin llave empieza con la base vacía.
Instancia: `mjosefa-cms`; clase: toda app con módulos `Offline` (el main lo genera `appkitc`).

## Etapa 1 — `webtyp/keyring`: «no hay» ≠ «no pude leer»

`browser/db.go`, `getKEKRecord`:

```go
	res, err := await.Request(req)
	if err != nil {
		return nil, keyring.Wrap("keyring/browser: read key record", err)
	}
	if !res.Truthy() {
		return nil, keyring.ErrNotFound
	}
```

`browser/keys.go`, `ensureKeys`: reemplazar el bloque de las líneas 17-24 por:

```go
	kekRec, err := getKEKRecord(recordDevice)
	switch {
	case err == nil:
		dek, err := unwrapDEK(kekRec.WrappedDEK, kekRec.Key, false)
		if err != nil {
			return js.Undefined(), keyring.Wrap("keyring/browser: unwrap device DEK", err)
		}
		cachedDEKHandle = dek
		return dek, nil
	case err != keyring.ErrNotFound:
		return js.Undefined(), err
	}
	// sin llave del equipo: primer uso en este navegador → se crea (resto de la función sin cambios)
```

`browser/sealer.go`, `OpenSealer`: crear la llave **solo** si `err == keyring.ErrNotFound`; cualquier otro error se
devuelve con `keyring.Wrap("keyring/browser: sealer key", err)`. Y nueva función exportada:

```go
// HasSealer reports whether this browser keeps the key of the sealer called name.
//
//	ok, err := browser.HasSealer("mjosefa-cms-" + userID)
func HasSealer(name string) (bool, error) {
	if name == "" {
		return false, ErrSealerName
	}
	if err := checkAvailable(); err != nil {
		return false, err
	}
	_, err := getKEKRecord(recordSealer + name)
	switch {
	case err == nil:
		return true, nil
	case err == keyring.ErrNotFound:
		return false, nil
	}
	return false, err
}
```

Pruebas en `tests/sealer_wasm_test.go`: `TestSealer_HasSealerAfterOpenAndDestroy` (`HasSealer` false → `OpenSealer`
→ true → `DestroySealer` → false) y `TestSealer_HasSealerRequiresName` (`""` → `ErrSealerName`). `gotest` verde.

## Etapa 2 — `webtyp/indexdb`: borrar una base

Archivo nuevo `delete.go` (`//go:build wasm`):

```go
// Delete removes the IndexedDB database name and everything in it; deleting one that does not exist is not an error.
// Close every Conn of name first: the browser waits for open connections before deleting.
//
//	err := indexdb.Delete("mjosefa-cms-42")
func Delete(name string) error {
	req := js.Global().Get("indexedDB").Call("deleteDatabase", name)
	if _, err := await.Request(req); err != nil {
		return dbError(deleteFailedText + name + ": " + err.Error())
	}
	return nil
}
```

`deleteFailedText = "indexdb: could not delete database "` junto a `duplicateModelText`. Import `webtyp.com/await`
(ya está en `go.mod`). Prueba wasm `TestDelete_RemovesRows` en `tests/`: `New(name, &m)`, insertar una fila, `Close`,
`Delete(name)`, `New(name, &m)` otra vez → 0 filas; y `Delete` de un nombre que no existe → `nil`.

## Etapa 3 — `webtyp/view` + `webtyp/layout`: un arranque fallido se dice

`view/session.go`: `ServerDown bool` se reemplaza (no se agrega al lado) por un solo campo, porque «el servidor no
contestó» y «no pudo arrancar» no pueden ser ciertos a la vez:

```go
// Blocked says why the app shows a message instead of its screens; the zero value shows the screens.
type Blocked uint8

const (
	NotBlocked         Blocked = iota
	ServerDidNotAnswer         // asking who is signed in got no answer (D76)
	CouldNotStart              // the session could not be built on this device; Run logged why
)
```

Campo: `Blocked Blocked // why the chassis shows a message instead of the screens`. Barrido (todos cambian en esta
etapa o la de `appkit`; `grep -rn "ServerDown" --include=*.go ~/Dev/Project/webtyp ~/Dev/Project/veltylabs | grep -v
cdproto` → vacío al final): `view/session.go`, `layout/app/browser.go`, `layout/tests/browser_test.go`,
`appkit/browser/browser.go`, `appkit/tests/session_test.go`, `auth/tests/read_me_test.go`, `apptest/netcut_test.go`.

`layout/app/browser.go`: `serverDown bool` → `blocked view.Blocked`; en `Render`:

```go
	switch {
	case s.blocked == view.ServerDidNotAnswer:
		return Div().Class("spa-root").Child(P().Text(lang.Translate(textServerDown).String()))
	case s.blocked == view.CouldNotStart:
		return Div().Class("spa-root").Child(P().Text(lang.Translate(textCouldNotStart).String()))
	case !s.signedIn:
```

`textCouldNotStart = lang.Text("The app could not start on this device. Reload the page; if it happens again, tell the administrator.")`.
Prueba en `layout/tests/browser_test.go`, copiando la de `ServerDown`: `TestSession_CouldNotStartShowsMessage`.
`langc sync .` en `layout`: 0 sin traducir (es: «La aplicación no pudo iniciar en este equipo. Recarga la página; si
vuelve a pasar, avisa al administrador.»).

## Etapa 4 — `webtyp/appkit`: el equipo abre y destruye base + llave juntas

1. **Prueba roja primero** en `tests/local_encryption_test.go`, con el código de hoy:
   `TestLocalEncryption_SignInAgainAfterSignOutOpens` — `openTestOfflineSession` como `u1`, crear una nota con el
   servidor arriba (como `SignOutKeepsKeyWhenQueuePending` pero sin `srv.stop()`), `s.SignOut()`, y
   `openTestOfflineSession` otra vez como `u1`; luego leer las notas por `screenCaller`
   (`router.Operation{Module: "notes", Entity: "secret_note", Action: model.Read}`, `&crud.ReadArgs{}`, `&secretNoteList{}`)
   → sin error. Hoy falla (la base guarda filas de la llave destruida). Anotar el error literal en el master.
2. `browser/offline.go`, interfaz del equipo: borrar `DestroySealer(name string) error` y agregar

```go
	// OpenLocal opens the database this device keeps for name, sealed with name's key (S2/D20). When name has no key —
	// never opened here, or destroyed — what an older key sealed under name is deleted first: nothing could read it.
	OpenLocal(name string, models ...model.Model) (storage.Conn, error)
	// DestroyLocal deletes name's database and then its key (crypto-shredding). Close every Conn of name first.
	DestroyLocal(name string) error
```

3. Borrar `Browser.Local`, `ErrNoLocal` y su chequeo (`offline.go:115`): un módulo `Offline` ya exige `Device`
   (`ErrNoDevice`). Cada `b.Local(` pasa a `b.Device.OpenLocal(` (`offline.go:140`, `:147`, `:404`).
4. `deviceSync` guarda también la base: `type deviceSync struct{ c *dbsync.Client; local storage.Conn }` y
   `s.Sync = deviceSync{c: c, local: local}`. En `signOut`, tras `device.Close()` y antes de `destroyLocal`, cerrar
   `local` (`dbsync.Client.Close` no la cierra: `dbsync/client.go:267`). `signOut` recibe `deviceSync` en vez de
   `*dbsync.Client`.
5. `deliverAndDestroyIfEmpty`: cerrar `local` **antes** de destruir; `withDevice` ya no cierra (solo reabre):

```go
func deliverAndDestroyIfEmpty(app appkit.App, b Browser, local storage.Conn, userID string) bool {
	pending, err := dbsync.Deliver(local, b.Caller.(*rpc.Caller), time.NowNano)
	if err != nil {
		app.Log("appkit:", err)
		return false
	}
	if pending != 0 {
		return false
	}
	if c, ok := local.(interface{ Close() error }); ok {
		_ = c.Close()
	}
	destroyLocal(app, b, userID)
	return true
}
```

   `destroyLocalSealer` se renombra `destroyLocal` y llama `b.Device.DestroyLocal`. En `deliverOthers`, si
   `deliverAndDestroyIfEmpty` devuelve `false`, cerrar `local` igual.
6. `frontend/local.go` nuevo (`//go:build wasm`); borrar `Device.DestroySealer` de `frontend/device.go`:

```go
// OpenLocal is the device's database for name: IndexedDB sealed column by column with name's key (S2/D20).
func (Device) OpenLocal(name string, models ...model.Model) (storage.Conn, error) {
	has, err := keyringbrowser.HasSealer(name)
	if err != nil {
		return nil, err
	}
	if !has { // what an older key sealed under name can never be read: start from an empty database
		if err := indexdb.Delete(name); err != nil {
			return nil, err
		}
	}
	raw, err := indexdb.New(name, models...)
	if err != nil {
		return nil, err
	}
	sealer, err := keyringbrowser.OpenSealer(name)
	if err != nil {
		if c, ok := raw.(interface{ Close() error }); ok {
			_ = c.Close()
		}
		return nil, err
	}
	return columncipher.Wrap(raw, sealer)
}

// DestroyLocal deletes name's database, then its key: a crash in between leaves a key over an empty database.
func (Device) DestroyLocal(name string) error {
	if err := indexdb.Delete(name); err != nil {
		return err
	}
	return keyringbrowser.DestroySealer(name)
}
```

7. `browser/browser.go`, `Run`: tras `app.Log("appkit:", err)`, antes de `return`:
   `layout.Show(view.Session{Name: app.Name, Log: app.Log, Blocked: view.CouldNotStart})`. Y `s.ServerDown = true`
   → `s.Blocked = view.ServerDidNotAnswer`.
8. Dobles: `testEncryptionDevice.local` → método `OpenLocal` con la misma regla que el real (sin llave en
   `d.sealers` → `delete(d.rawDBs, name)` antes de abrir); `DestroySealer` → `DestroyLocal` (borra `rawDBs[name]` y
   `sealers[name]`). `fakePasskeyDevice` (`passkey_device_test.go:39`) y `offline_test.go:101-104,143` se ajustan; la
   prueba de `ErrNoLocal` se borra.
9. Prueba wasm `tests/local_device_wasm_test.go`: `TestDevice_OpenLocalWithoutKeyStartsEmpty` — `OpenLocal(name, &m)`,
   insertar una fila, `Close`, `keyringbrowser.DestroySealer(name)` (solo la llave: lo que deja un navegador limpiado a
   medias), `OpenLocal` otra vez → 0 filas y sin error. Y `TestDevice_DestroyLocalDeletesRows`.
10. `gotest` verde; la prueba del punto 1 ahora pasa. `grep -rn "DestroySealer\|ErrNoLocal\|b\.Local\b" appkit` →
    solo `keyringbrowser.DestroySealer` dentro de `frontend/local.go`. README «A module that works offline»: el main
    da `Device: frontend.Device{}` y nada más.

## Etapa 5 — `webtyp/appkitc` y el main generado

`templates.go:200-211`: borrar el bloque `b.Local = func…` completo y los imports que solo él usaba (`indexdb`,
`columncipher`, `keyringbrowser`, `model`, `storage` — cada uno solo si ya nadie lo usa en la plantilla).
`tests/maingen_test.go:423`: la lista esperada pasa a no contener `keyringbrowser.OpenSealer(name)` ni
`columncipher.Wrap(raw, sealer)`, y comprobar que el main con `WorksOffline` **no** contiene `b.Local`. `gotest`
verde. `webtyp/app`: reinstalar `webtyp` desde la copia local (`go install ./cmd/webtyp`).

## Etapa 6 — `mjosefa-cms`

Regenerar `web/browser/main.go` (arrancar con `webtyp` o `appkitc`; nunca a mano). `tests/menu_test.go`: borrar
`b.Local = …` (línea 26); `testDevice` cambia `DestroySealer` por `OpenLocal` (devuelve `mem.New(), nil`) y
`DestroyLocal` (devuelve `nil`). `go.mod`: `replace` locales de `keyring`, `indexdb`, `view`, `layout`, `appkit` (los
que falten). `gotest` (todo ✅ salvo `stories`, como antes).

**En vivo (MCP `webtyp`):** con el perfil que quedó en «Loading…» (o recreando el caso: entrar, crear un paciente con
el servidor arriba, salir, volver a entrar): `start_development` en `mjosefa-cms`, `browser_navigate` a la raíz →
se ven las pantallas (no «Loading…»); `browser_get_console` sin `keyring: the value was not sealed`. Captura
`docs/img/local-sealed-1.png`.

## Entrega

| Etapa | Repo | Verificación |
|---|---|---|
| 1 | `keyring` | `gotest` verde con las 2 pruebas nuevas |
| 2 | `indexdb` | `gotest` verde con `TestDelete_RemovesRows` |
| 3 | `view`, `layout` | `gotest` verde en ambos; `langc sync .` 0 sin traducir; `ServerDown` no aparece |
| 4 | `appkit` | prueba roja anotada → verde; `gotest` verde; grep de borrados vacío |
| 5 | `appkitc`, `app` | `gotest` verde; `webtyp` reinstalado |
| 6 | `mjosefa-cms` | `gotest` (salvo `stories`); en vivo abre; captura |

Al terminar: documentación de `appkit` (`README.md` «A module that works offline», `docs/ARCHITECTURE.md` sección
del equipo) y de `keyring` (`HasSealer`) al día; marcar el paso 30 `✅ local` en el master y borrar este archivo
**solo** en la Puerta C.
