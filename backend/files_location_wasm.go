//go:build wasm

package backend

import "webtyp.com/crud"

// openFiles: in a Worker the files live in the bucket bound to it (cloudflare/r2), never in a folder.
func openFiles(_ string) (crud.FileStore, error) { return nil, ErrFilesR2NotBuilt }
