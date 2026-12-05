//go:build !wasm

package backend

import (
	"os"
	"strings"

	"webtyp.com/crud"
	"webtyp.com/disk"
	"webtyp.com/fmt"
)

// openFiles opens the app's files store from Locations.Files (FILES_LOCATION): a folder on this machine. The folder
// must exist: a typo never creates a stray folder that silently keeps the clinic's photos.
func openFiles(location string) (crud.FileStore, error) {
	if strings.HasPrefix(location, r2Scheme) {
		return nil, ErrFilesR2NotBuilt
	}
	info, err := os.Stat(location)
	if err != nil || !info.IsDir() {
		return nil, fmt.Err(errFilesNotAFolder, location)
	}
	return disk.Files{Root: location}, nil
}
