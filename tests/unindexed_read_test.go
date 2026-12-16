package tests

import (
	"strings"
	"testing"

	"webtyp.com/appkit/backend"
	"webtyp.com/fmt"
	"webtyp.com/model"
)

type unindexedModel struct {
	ID   string
	Code string
}

func (m *unindexedModel) ModelName() string { return "unindexed_item" }
func (m *unindexedModel) Schema() []model.Field {
	return []model.Field{
		{Name: "id", Type: model.Text(), DB: &model.FieldDB{PK: true}},
		{Name: "code", Type: model.Text()},
	}
}
func (m *unindexedModel) Pointers() []any                { return []any{&m.ID, &m.Code} }
func (m *unindexedModel) IsNil() bool                    { return m == nil }
func (m *unindexedModel) EncodeFields(model.FieldWriter) {}
func (m *unindexedModel) DecodeFields(model.FieldReader) {}

func TestBackend_LogsUnindexedReadOnce(t *testing.T) {
	var logs []string
	var captured *backend.Deps
	p := part("unindexed", func(d backend.Deps) (model.ModuleNaming, error) {
		captured = &d
		return fakeOps{}, nil
	})
	app, b, s := kit(p)
	app.Log = func(args ...any) {
		var parts []string
		for _, a := range args {
			parts = append(parts, fmt.Sprintf("%v", a))
		}
		logs = append(logs, strings.Join(parts, " "))
	}
	build(t, app, b, s)

	_ = captured.DB.Query(&unindexedModel{}).Where("code").Eq("abc").ReadOne()
	_ = captured.DB.Query(&unindexedModel{}).Where("code").Eq("def").ReadOne()

	count := 0
	for _, l := range logs {
		if strings.Contains(l, "no index covers") && strings.Contains(l, "unindexed_item") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected 1 unindexed log, got %d (logs: %v)", count, logs)
	}
}
