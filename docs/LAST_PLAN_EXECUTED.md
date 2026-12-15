---
PLAN: "fix(appkit): cerrar sesión cierra el cliente dbsync del dispositivo (OFFLINE_DELIVERY_ONCE D2)"
EXECUTOR: local
REVIEWER: none
---

> Lee `AGENTS.md` en la raíz del repo antes de cualquier cambio.
> **Termina solo:** cuando la verificación de entrega pase, deja el árbol listo; no preguntes si seguir.

# Plan — `signOut` es dueño del cliente del dispositivo

Master: `webtyp/docs/OFFLINE_DELIVERY_ONCE_MASTER_PLAN.md` (D2). **Requiere** `webtyp/dbsync/docs/PLAN_CLOSE_WAITS.md` hecho en local (D1).

## El defecto (comprobado 2026-12-15)

Al cerrar sesión, `signOut` (`browser/offline.go` ~257) nunca cierra el `*dbsync.Client` que abrió `withDevice` (`browser/offline.go` ~171). Ese cliente sigue sincronizando cada 30 s con la cola de quien salió. Cuando la siguiente persona entra, `deliverOthers` (`browser/offline.go` ~385) abre **otra** entrega (`dbsync.Deliver`) sobre la misma cola, y las dos mandan la misma escritura. En el navegador la página se recarga al salir (`dom.Navigate("")`), pero hasta que se descarga el cliente viejo sigue vivo, y en las pruebas (dos sesiones en el mismo proceso) el servidor guarda dos filas.

Prueba que lo muestra: `tests/local_encryption_test.go` `TestLocalEncryption_SignOutKeepsKeyWhenQueuePending` falla ~1 de cada 3 corridas (`server rows = 2`). Medido en una copia: solo D1 → 15/30 fallos; solo cerrar en `signOut` → 6/16; ambos → 0/40 y 0/30 con `-race`.

**Hueco (bug-fix-flow paso 2):** un `Close()` que había que acordarse de llamar. Se cierra quitando la opción de olvidarlo: `signOut` recibe el cliente mismo (no una función que lee lo pendiente), lo cierra y lee lo pendiente de él. Es el único camino de salida de sesión.

## Etapa 0 — conectar el `dbsync` local

En `go.mod` de `appkit`: `go mod edit -replace webtyp.com/dbsync=../dbsync` (no se quita a mano: `gopush` de `dbsync` lo quita). `go mod tidy`.

## Etapa 1 — confirmar que falla

`go test ./tests/ -run TestLocalEncryption_SignOutKeepsKeyWhenQueuePending -count=30` → al menos un fallo `server rows`.

## Etapa 2 — el arreglo

1. `browser/offline.go`, `signOut`: la firma pasa de `signOut(app appkit.App, b Browser, userID string, pending func() int)` a `signOut(app appkit.App, b Browser, userID string, device *dbsync.Client)`. Reemplazar el bloque `if pending != nil && pending() == 0 { destroyLocalSealer(app, b, userID) }` por:
   ```go
   pending := 0 // no device client: nothing of theirs is queued in this tab
   if device != nil {
       if err := device.Close(); err != nil { // it waits for a sync in flight; nothing leaves it afterwards
           app.Log("appkit:", err)
       }
       pending = device.Status().Pending
   }
   if pending == 0 {
       destroyLocalSealer(app, b, userID)
   }
   ```
   Actualizar el comentario de la función: agregar «closes this person's device client, so only the next open delivers what they left queued (D14)».
2. `browser/browser.go` ~109: el cierre `s.SignOut` pasa a
   ```go
   s.SignOut = func() {
       device, _ := s.Sync.(deviceSync) // the zero deviceSync (nil client) when this session never opened the device
       signOut(app, b, signedIn, device.c)
   }
   ```
   Se borra la función anónima que leía `s.Sync.Status().Pending`.
3. `go vet ./...` y `gofmt -l .` sin salida.

## Etapa 3 — documentación

- `docs/ARCHITECTURE.md`: donde describe cerrar sesión (buscar `signOut` o `D14`), una frase: «cerrar sesión cierra el cliente `dbsync` del dispositivo; lo que quedó en cola lo entrega la siguiente apertura (`deliverOthers`)».
- `docs/TESTS.md`: en la fila de `TestLocalEncryption_SignOutKeepsKeyWhenQueuePending`, agregar «la escritura llega una sola vez».

## Verificación de entrega

- `gotest` en `webtyp/appkit` ✅ (incluye `sides` 0).
- `go test -race ./tests/ -run TestLocalEncryption -count=50` → 0 fallos.
- Este árbol lleva además trabajo sin publicar de SIGNIN_SIDES (D2 y limpieza de `sides`, ver su fila F7): no tocarlo, se publica junto.
- No publicar: el orden lo da el master.
