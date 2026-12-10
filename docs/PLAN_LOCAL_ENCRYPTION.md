---
PLAN: "feat: cifrado local por persona con keyring/browser y columncipher (S-F3 / OFFLINE F5b)"
---

> Read AGENTS.md at the repo root before any change.
> Termina por tu cuenta: ejecuta todas las etapas en orden, corre el delivery check al final y no pauses para pedir permiso ni reportar avances intermedios. Haz commit tras cada etapa y nunca uses `git reset`, `git restore`, `git checkout -- <file>` ni `git stash` sobre tu propio trabajo.

## Tools
```bash
go install webtyp.com/devflow/cmd/gotest@latest
go install webtyp.com/definitionc/cmd/definitionc@latest
export PATH="$PATH:$(go env GOPATH)/bin"
```
Entorno: `GOPRIVATE=webtyp.com/*,github.com/veltylabs/*`, `GOFLAGS=-mod=mod`. Nunca edites `go.sum` a mano; usa solo `go mod tidy`. En local, usar `replace` en `go.mod` hacia `keyring`, `columncipher`, `model`, `outbox`, `appkit` y `appkitc` mientras no estén publicados.

## APIs used (verificadas en código local)
| Símbolo | Firma exacta | Archivo |
|---|---|---|
| `keyringbrowser.OpenSealer` | `func OpenSealer(name string) (*Sealer, error)` | `webtyp/keyring/browser/sealer.go:27` |
| `(*keyringbrowser.Sealer).Seal` | `func (s *Sealer) Seal(plain []byte) ([]byte, error)` | `webtyp/keyring/browser/sealer.go:59` |
| `(*keyringbrowser.Sealer).Open` | `func (s *Sealer) Open(sealed []byte) ([]byte, error)` | `webtyp/keyring/browser/sealer.go:69` |
| `keyringbrowser.DestroySealer` | `func DestroySealer(name string) error` | `webtyp/keyring/browser/sealer.go:84` |
| `columncipher.Wrap` | `func Wrap(inner storage.Conn, s Sealer) (storage.Conn, error)` | `webtyp/columncipher/columncipher.go:30` |
| `dbsync.Deliver` | `func Deliver(local storage.Conn, remote *rpc.Caller, now func() wtime.Nano) (int, error)` | `webtyp/dbsync/deliver.go:18` |

Si una firma real difiere de esta tabla, detente y repórtalo; nunca la adaptes adivinando.

## Ecosystem search
- Cifrado de columnas sobre `storage.Conn`: **reusar** `webtyp/columncipher` (`Wrap`, ya listo en S-F2).
- Clave no extraíble por persona en el navegador: **reusar** `webtyp/keyring/browser` (`OpenSealer`, `DestroySealer`, ya listo en S-F1).
- Cableado del main generado del navegador: **extender** `webtyp/appkitc/templates.go` (línea 199) y `webtyp/appkit/browser/offline.go` + `webtyp/appkit/frontend/device.go`.

## Design gate (`api-design`)
1. **Prior art:**
   - Web Crypto API [non-extractable CryptoKey in IndexedDB](https://developer.mozilla.org/en-US/docs/Web/API/SubtleCrypto/wrapKey): clave de datos envuelta por clave del equipo; borrar la clave hace ilegibles los datos (crypto-shredding).
   - OWASP [Cryptographic Storage Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Cryptographic_Storage_Cheat_Sheet.html): envelope encryption + destrucción de clave al fin del ciclo de vida.
   - `webtyp/appkit` (`browser.Device` + `frontend.Device{}`): toda capacidad exclusiva del navegador entra por `browser.Device` inyectado desde `web/browser/main.go`.
2. **Novice-name test:**
   - `DestroySealer(name string) error` en `browser.Device`: mismo nombre exacto que `keyring/browser.DestroySealer`, verbo + sustantivo literal.
3. **Complexity ledger:**
   ```
   Conceptos que aprende el dev       +0 / −0 (la app no escribe nada extra: appkitc lo genera)
   Archivos a tocar en una app        +0 / −0 (regenerar web/browser/main.go)
   Líneas en el sitio de llamada      +0 / −0
   Formas de hacer lo mismo           +0 / −0 (una sola jerarquía de claves: keyring/browser)
   ```
4. **Where it belongs:**
   - **Acoplamiento:** `appkit/browser` no importa `keyring/browser` ni `indexdb`; recibe `Local` ya envuelto y destruye la clave por `Device.DestroySealer`.
   - **DRY:** la regla «destruir la clave solo cuando la cola de esa persona está vacía» vive una sola vez en `appkit/browser/offline.go`.
   - **Cero deuda:** no hay claves duplicadas ni lógica de cifrado en `clinical_encounter` ni en `mjosefa-cms`.
5. **What does this change delete?**
   - Ningún archivo; añade cifrado en reposo y crypto-shredding seguro al flujo offline existente.

## Etapas

### Etapa 1 — `webtyp/appkit`: ciclo de vida de la clave en `browser/offline.go` y `frontend/device.go`
1. En `webtyp/appkit/browser/offline.go`:
   - En la interfaz `Device`, agregar `DestroySealer(name string) error`.
   - Mantener referencia al `*dbsync.Client` activo (o pasar `pending func() int` a `signOut`).
   - En `signOut(app, b, userID)`:
     - Si la persona tiene `0` cambios pendientes en su cola (`pending() == 0`), llamar `b.Device.DestroySealer(localName(app, userID))` y quitar `userID` de `offlinePeople`.
     - Si tiene `> 0` cambios pendientes, **NO destruir la clave** (S2/D20: `outbox_mutation.payload` está cifrado con ella) y mantener `userID` en `offlinePeople`.
   - En `deliverOthers(app, b, tables, except)`:
     - Capturar `pending, err := dbsync.Deliver(local, b.Caller.(*rpc.Caller), time.NowNano)`.
     - Si `err == nil && pending == 0`: llamar `b.Device.DestroySealer(localName(app, userID))` y quitar `userID` de `offlinePeople` (agregar helper `removeOfflinePerson(userID string) error`).
   - Al abrir sesión de un nuevo día (`withDevice`): si `userID` tenía datos de un día anterior ya sincronizados (`pending == 0` tras `Deliver` o sin pendientes antes de abrir), destruir su clave vieja antes de abrir `b.Local` para que nazca una clave nueva y se re-sincronice limpio el día actual.
2. En `webtyp/appkit/frontend/device.go`:
   - Implementar `func (Device) DestroySealer(name string) error { return keyringbrowser.DestroySealer(name) }` importando `keyringbrowser "webtyp.com/keyring/browser"`.
3. En `webtyp/appkit/tests/`:
   - Actualizar los fakes de `Device` para implementar `DestroySealer(string) error`.
   - Agregar `tests/local_encryption_test.go` (y sus filas en `docs/TESTS.md`):
     - `TestLocalEncryption_SignOutDestroysKeyWhenQueueEmpty`: persona sin pendientes cierra sesión → `DestroySealer(tenant+"-"+user)` llamado; datos anteriores ilegibles con clave nueva.
     - `TestLocalEncryption_SignOutKeepsKeyWhenQueuePending`: persona escribe sin conexión, cierra sesión → `DestroySealer` NO llamado; otra persona abre el equipo (simulando 4 días después) → `deliverOthers` entrega los cambios al servidor → `pending == 0` → `DestroySealer` llamado y los cambios llegan legibles al servidor.
   - Correr `gotest` en `webtyp/appkit` ✅.

### Etapa 2 — `webtyp/appkitc`: envolver `b.Local` con `columncipher` + `keyring/browser`
1. En `webtyp/appkitc/templates.go` (alrededor de línea 199, cuando `.HasOffline`):
   - Importar `"webtyp.com/columncipher"`, `keyringbrowser "webtyp.com/keyring/browser"`, `"webtyp.com/model"`, `"webtyp.com/storage"`.
   - Generar:
     ```go
     b.Local = func(name string, models ...model.Model) (storage.Conn, error) {
         raw, err := indexdb.New(name, models...)
         if err != nil {
             return nil, err
         }
         sealer, err := keyringbrowser.OpenSealer(name)
         if err != nil {
             return nil, err
         }
         return columncipher.Wrap(raw, sealer)
     }
     ```
2. Actualizar `webtyp/appkitc/tests/maingen_test.go` (línea 422+) para verificar `columncipher.Wrap` y `keyringbrowser.OpenSealer`.
3. Correr `gotest` en `webtyp/appkitc` ✅ y reinstalar `webtyp` (`cd webtyp/app && go install ./cmd/webtyp`) si `app` embebe `appkitc`.

### Etapa 3 — `veltylabs/modules/clinical_encounter`: marcar campos clínicos con `EncryptedOnDevice: true`
1. En `veltylabs/modules/clinical_encounter/definition.go`, agregar `DB: &model.FieldDB{EncryptedOnDevice: true}` a los campos de texto libre clínico (nunca a ids, fechas, claves foráneas ni `status`):
   - `MedicalHistoryModel`: `reason`, `diagnostic`, `prescription`, `cie10_code`
   - `AddendumModel`: `text`
   - `EndoscopyReportModel`: `referred_by`, `indication`, `premedication`, `esophagus`, `stomach`, `pylorus`, `duodenum`, `conclusion`
2. Ejecutar `definitionc .` en `veltylabs/modules/clinical_encounter` para regenerar `definition_gen.go`.
3. Correr `gotest` en `veltylabs/modules/clinical_encounter` ✅ (confirmando que `definitioncheck` acepta todas las marcas y las pruebas pasan).

### Etapa 4 — `veltylabs/mjosefa-cms`: actualizar `testDevice`, regenerar `web/browser/main.go` y verificar
1. En `veltylabs/mjosefa-cms/tests/menu_test.go`, agregar `func (testDevice) DestroySealer(string) error { return nil }` en `testDevice`.
2. Regenerar `web/browser/main.go` con `appkitc` (o actualizar su bloque `b.Local` al generado en Etapa 2) y correr `go mod tidy` con los `replace` locales de `keyring`, `columncipher`, `appkit`, `clinical_encounter`.
3. Verificar `GOOS=js GOARCH=wasm go build ./web/browser` y `gotest` en `veltylabs/mjosefa-cms` ✅.
4. Documentar en la guía de instalación de `mjosefa-cms` (decisión S4) la activación de cifrado de disco del SO en PC (BitLocker / LUKS / FileVault).

## Delivery check
- `gotest` en verde en `webtyp/appkit`, `webtyp/appkitc`, `veltylabs/modules/clinical_encounter` y `veltylabs/mjosefa-cms`.
- `TestLocalEncryption_SignOutDestroysKeyWhenQueueEmpty` y `TestLocalEncryption_SignOutKeepsKeyWhenQueuePending` en verde y listados en `appkit/docs/TESTS.md`.

| Etapa | Repo | Qué | Estado |
|---|---|---|---|
| 1 | `webtyp/appkit` | `Device.DestroySealer`, `signOut`/`deliverOthers` + tests | ✅ |
| 2 | `webtyp/appkitc` | `b.Local` envuelto con `columncipher.Wrap` + `keyringbrowser.OpenSealer` | ✅ |
| 3 | `veltylabs/modules/clinical_encounter` | `EncryptedOnDevice: true` en campos clínicos + `definitionc` | ✅ |
| 4 | `veltylabs/mjosefa-cms` | `web/browser/main.go`, `testDevice`, `gotest` y nota de cifrado de disco | ✅ (`vet`/`style`/`race`/`tests`/`browser` ✅; `stories ❌` preexistente `web/server`→`jsvalue`) |
