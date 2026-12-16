---
PLAN: "feat(appkit): Browser.Device entrega las ceremonias de passkey; SecondFactor se construye con las dependencias de pantalla"
EXECUTOR: local
REVIEWER: none
---

> Lee `AGENTS.md` en la raíz del repo antes de cualquier cambio. Este repo tiene trabajo sin publicar de otras olas
> (`backend/`, `browser/`, `tests/offline_test.go`…): no lo reviertas ni lo apartes; trabaja encima.

# Plan: passkeys por `Browser.Device` (ACCESS_STEP_UP D11 = P9 A, F4b)

## Requisitos (en local, con `replace`)
`webauthn` (`docs/PLAN.md`), `view` (`view.Device`, `BrowserDeps.Device`), `auth` (`docs/PLAN_PASSKEY_DEVICE.md`) y `keyring`
(fila F4b-keyring del master) hechos. Por qué `keyring`: `appkit/frontend` importa `keyring/browser`, que usa la API vieja
`webauthn.Create/Get/Available`; con `webauthn` ≥ v0.1.34 el lado navegador de `appkit` no compila.
`appkit/go.mod` ya tiene `replace` a `../auth` y `../access`; agrega `../webauthn`, `../view` y `../keyring`; `go mod tidy`
(hoy también lo pide: `GOOS=js GOARCH=wasm go vet ./frontend/` → «updates to go.mod needed»). No hay `tests/go.mod`.

## Búsqueda en el ecosistema
Reusa `browser.Device` (`browser/offline.go:41`), `webauthn.Ceremonies`, `webauthn/frontend.Ceremonies{}` y
`view.Device`/`BrowserDeps.Device`. Nada nuevo: `Device` reúne contratos que ya existen.

## Etapa 1 — `browser.Device` reúne la capacidad
`browser/offline.go`, interfaz `Device`: la línea `WarnOnLeave(pending func() bool) // D11: …` se reemplaza por los dos
contratos embebidos (el método sigue existiendo, ahora declarado en `view`):
```go
type Device interface {
	view.Device            // WarnOnLeave: what a screen may use
	webauthn.PasskeyDevice // Passkeys: the browser's passkey ceremonies, asked by passkeyentry
	dbsync.TabLock
	… // el resto igual
}
```
Así el equipo del navegador que no sabe de passkeys **no compila**; la pantalla lo pide por aserción sobre `view.Device`.
Actualiza el comentario de `Device` («…y las ceremonias de passkey»).
`ErrNoDevice` cambia de texto (un solo error para los tres casos):
```go
ErrNoDevice = errors.New("appkit: Browser.Device is nil — the browser main must give it appkit/frontend.Device{} (sign-in, second factor and offline modules need it)")
```

## Etapa 2 — `frontend/device.go`
```go
// Passkeys is the browser's passkey ceremonies.
func (Device) Passkeys() webauthn.Ceremonies { return webauthnfrontend.Ceremonies{} }
```
(imports `"webtyp.com/webauthn"` y `webauthnfrontend "webtyp.com/webauthn/frontend"`).

## Etapa 3 — `browser/browser.go`
1. Campo: `SecondFactor func(d view.BrowserDeps) view.SecondFactor // optional: builds the second factor over the screen deps (passkeyentry.SecondFactor)`.
2. En `browserDeps(app, b)` (la que llama `NewSession` en la línea ~89; su `return view.BrowserDeps{Caller: …}` final, línea ~313): si
   `len(b.SignIn) > 0 || b.SecondFactor != nil` y `b.Device == nil` → `return view.BrowserDeps{}, ErrNoDevice`;
   el valor devuelto lleva `Device: b.Device` (un `browser.Device` nil se convierte en un `view.Device` nil).
3. En `NewSession`, líneas ~103-104 (`d` ya viene de `browserDeps`, con `Device`):
```go
	if b.SecondFactor != nil {
		d.SecondFactor = b.SecondFactor(d)
	}
	s := view.Session{Name: app.Name, Caller: b.Caller, Zone: d.Zone, SecondFactor: d.SecondFactor, Log: app.Log}
```

## Etapa 4 — tests
- Dobles de `Device`: `tests/local_encryption_test.go` (`testEncryptionDevice`) y cualquier otro que `gotest` señale
  ganan `func (…) Passkeys() webauthn.Ceremonies { return nil }`.
- Test nuevo en `tests/` (sigue el estilo de los existentes que llaman `browser.Run`/`Screens`): un `Browser` con
  `SignIn: []view.EntryScreen{…}` y `Device: nil` devuelve `browser.ErrNoDevice`; con un `Device` doble cuyo
  `Passkeys()` devuelve un `webauthn.Ceremonies` falso, la función de `Browser.SecondFactor` recibe un `d` cuyo
  `d.Device.(webauthn.PasskeyDevice).Passkeys()` es ese falso.

## Etapa 5 — consumidores y docs
- `README.md`: ejemplo `SecondFactor: passkeyentry.SecondFactor`; `Device` obligatorio con sign-in.
- Skill `webtyp/devskills/skills/sign-in-and-permissions/SKILL.md`: una línea «las ceremonias de passkey llegan por
  `Browser.Device` → `view.BrowserDeps.Device`, y la pantalla las pide con `d.Device.(webauthn.PasskeyDevice)`; `config`
  nunca importa `webauthn/frontend`»; `devskills -f`.

## Verificación de entrega
```bash
cd ~/Dev/Project/webtyp/appkit
go build ./... && go vet ./...
GOOS=js GOARCH=wasm go vet ./frontend/ ./browser/
gotest
langc sync .
```
Luego marca F4b-appkit 🟢 local en el master. Siguen las filas F4b-mjosefa-cms y F4b-appkitc del master. No publiques.
