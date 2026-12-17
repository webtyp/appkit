package frontend_test

import (
	"testing"

	"webtyp.com/appkit/frontend"
	keyringfrontend "webtyp.com/keyring/frontend"
	"webtyp.com/model"
	"webtyp.com/storage"
)

type localTestRow struct {
	ID   string
	Body string
}

func (r *localTestRow) ModelName() string { return "local_test_row" }
func (r *localTestRow) Schema() []model.Field {
	return []model.Field{
		{Name: "ID", Type: model.Text(), DB: &model.FieldDB{PK: true}},
		{Name: "Body", Type: model.Text()},
	}
}
func (r *localTestRow) Values() []any               { return []any{r.ID, r.Body} }
func (r *localTestRow) Pointers() []any             { return []any{&r.ID, &r.Body} }
func (r *localTestRow) EncodeFields(model.FieldWriter) {}
func (r *localTestRow) DecodeFields(model.FieldReader) {}
func (r *localTestRow) IsNil() bool                 { return r == nil }

// OpenLocal deletes any database whose key was destroyed and starts empty instead of failing with ErrCannotOpen.
func TestDevice_OpenLocalWithoutKeyStartsEmpty(t *testing.T) {
	name := t.Name()
	dev := frontend.Device{}

	db, err := dev.OpenLocal(name, &localTestRow{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("", storage.Query{
		Action:  storage.ActionCreate,
		Table:   "local_test_row",
		Columns: []string{"ID", "Body"},
		Values:  []any{"1", "secret"},
	}, &localTestRow{ID: "1", Body: "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := db.(interface{ Close() error }).Close(); err != nil {
		t.Fatal(err)
	}
	if err := keyringfrontend.DestroySealer(name); err != nil {
		t.Fatal(err)
	}

	db2, err := dev.OpenLocal(name, &localTestRow{})
	if err != nil {
		t.Fatalf("OpenLocal after DestroySealer = %v", err)
	}
	defer func() { _ = db2.(interface{ Close() error }).Close() }()

	rows, err := db2.Query("", storage.Query{Action: storage.ActionReadAll, Table: "local_test_row"}, &localTestRow{})
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("expected 0 rows after OpenLocal without key")
	}
}

// DestroyLocal removes both the database rows and its key.
func TestDevice_DestroyLocalDeletesRows(t *testing.T) {
	name := t.Name()
	dev := frontend.Device{}

	db, err := dev.OpenLocal(name, &localTestRow{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("", storage.Query{
		Action:  storage.ActionCreate,
		Table:   "local_test_row",
		Columns: []string{"ID", "Body"},
		Values:  []any{"1", "secret"},
	}, &localTestRow{ID: "1", Body: "secret"}); err != nil {
		t.Fatal(err)
	}
	if err := db.(interface{ Close() error }).Close(); err != nil {
		t.Fatal(err)
	}
	if err := dev.DestroyLocal(name); err != nil {
		t.Fatal(err)
	}

	db2, err := dev.OpenLocal(name, &localTestRow{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db2.(interface{ Close() error }).Close() }()

	rows, err := db2.Query("", storage.Query{Action: storage.ActionReadAll, Table: "local_test_row"}, &localTestRow{})
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("expected 0 rows after DestroyLocal")
	}
}
