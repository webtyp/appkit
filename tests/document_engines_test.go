package tests

import (
	"testing"

	"webtyp.com/appkit/browser"
	"webtyp.com/document"
	"webtyp.com/view"
)

type stubDocEngine struct {
	keeps document.Retention
	paper document.Paper
}

func (s stubDocEngine) Supports(keeps document.Retention, paper document.Paper) bool {
	return keeps == s.keeps && paper == s.paper
}

func (s stubDocEngine) Render(_ *document.Doc, done func(document.Rendered, error)) {
	done(document.Rendered{Format: document.FormatPDF, Bytes: []byte("%PDF-1.4")}, nil)
}

func TestBrowserFailsStartupWhenRequiredDocumentEngineIsMissing(t *testing.T) {
	screens := func(d view.BrowserDeps) []view.Screen {
		_ = d.Documents.Require(document.FixedCopy, document.Letter)
		return nil
	}

	app, bMissing := browserKit(browser.Module{Name: "reports", Screens: screens})
	if _, err := newSession(app, bMissing); err == nil {
		t.Fatal("expected startup error when required document engine is missing")
	}

	app, bOK := browserKit(browser.Module{Name: "reports", Screens: screens})
	bOK.DocumentEngines = []document.Engine{stubDocEngine{keeps: document.FixedCopy, paper: document.Letter}}
	if _, err := newSession(app, bOK); err != nil {
		t.Fatalf("expected startup to succeed with matching engine, got: %v", err)
	}
}
