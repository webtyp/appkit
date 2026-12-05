package tests

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"webtyp.com/appkit/backend"
	"webtyp.com/crud"
	"webtyp.com/ddl"
	"webtyp.com/input"
	"webtyp.com/model"
)

// photo is an entity with one file field: it mounts only when the app gave crud a files store.
type photo struct{ ID, Image string }

func (p *photo) ModelName() string                { return "photo" }
func (p *photo) Allow() model.Action              { return model.Create | model.Read }
func (p *photo) IsNil() bool                      { return p == nil }
func (p *photo) Pointers() []any                  { return []any{&p.ID, &p.Image} }
func (p *photo) EncodeFields(w model.FieldWriter) { w.String("id", p.ID); w.String("image", p.Image) }
func (p *photo) DecodeFields(r model.FieldReader) {}
func (p *photo) Schema() []model.Field {
	return []model.Field{
		{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}},
		{Name: "image", Type: input.ImageFile(1 << 20)},
	}
}

type photoList []photo

func (l *photoList) Append() model.Fielder            { *l = append(*l, photo{}); return &(*l)[len(*l)-1] }
func (l *photoList) Len() int                         { return len(*l) }
func (l *photoList) At(i int) model.Fielder           { return &(*l)[i] }
func (l *photoList) IsNil() bool                      { return l == nil }
func (l *photoList) EncodeFields(w model.FieldWriter) {}
func (l *photoList) DecodeFields(r model.FieldReader) {}

var photoRules = model.Rules{Create: model.HaveNoBusinessRule, Read: model.HaveNoBusinessRule}

type photoMod struct{ store crud.Store }

func (m photoMod) ModelName() string { return "photos" }
func (m photoMod) Definition() model.ModuleDefinition {
	return model.ModuleDefinition{Name: "photos", Entities: []model.Definition{{Name: "photo", Allow: model.Create | model.Read, Rules: photoRules}}}
}
func (m photoMod) MountOperations(reg crud.Registry) {
	reg.AddStoredEntity(crud.StoredEntity{Model: &photo{}, NewList: func() model.ModelSlice { return &photoList{} }, Store: m.store, Rules: photoRules})
}

func buildWithFiles(t *testing.T, files string) error {
	t.Helper()
	t.Cleanup(func() { crud.SetDefaultFiles(nil) })
	app, b, s := kit()
	_, err := backend.Build(app, b, s, backend.Locations{Database: "mem", Files: files}, ddl.Schema{})
	return err
}

func TestFiles_FolderReachesTheFileEntity(t *testing.T) {
	if err := buildWithFiles(t, t.TempDir()); err != nil {
		t.Fatalf("Build: %v", err)
	}

	err := crud.Mount(nil, nil, nil, photoMod{store: fakeTableStore{}})

	if err != nil {
		t.Fatalf("an entity with a file field must mount once FILES_LOCATION is a folder, got %v", err)
	}
}

func TestFiles_NoLocationRefusesTheFileEntity(t *testing.T) {
	if err := buildWithFiles(t, ""); err != nil {
		t.Fatalf("Build: %v", err)
	}

	err := crud.Mount(nil, nil, nil, photoMod{store: fakeTableStore{}})

	if err == nil || !strings.Contains(err.Error(), "FILES_LOCATION") {
		t.Fatalf("want the mount refused naming FILES_LOCATION, got %v", err)
	}
}

func TestFiles_MissingFolderStopsTheApp(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "typo")

	err := buildWithFiles(t, missing)

	if err == nil || !strings.Contains(err.Error(), "FILES_LOCATION") || !strings.Contains(err.Error(), missing) {
		t.Fatalf("want an error naming FILES_LOCATION and %s, got %v", missing, err)
	}
}

func TestFiles_R2NotBuiltYet(t *testing.T) {
	err := buildWithFiles(t, "r2://clinic-photos")

	if !errors.Is(err, backend.ErrFilesR2NotBuilt) {
		t.Fatalf("want ErrFilesR2NotBuilt, got %v", err)
	}
}
