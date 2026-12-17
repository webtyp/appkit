package frontend

import (
	"webtyp.com/columncipher"
	indexdb "webtyp.com/indexdb/frontend"
	keyringfrontend "webtyp.com/keyring/frontend"
	"webtyp.com/model"
	"webtyp.com/storage"
)

// OpenLocal is the device's database for name: IndexedDB sealed column by column with name's key (S2/D20).
func (Device) OpenLocal(name string, models ...model.Model) (storage.Conn, error) {
	has, err := keyringfrontend.HasSealer(name)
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
	sealer, err := keyringfrontend.OpenSealer(name)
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
	return keyringfrontend.DestroySealer(name)
}
