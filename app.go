package appkit

import (
	"errors"

	"webtyp.com/auth"
	"webtyp.com/country"
	"webtyp.com/definitioncheck"
	"webtyp.com/fmt"
	"webtyp.com/model"
	"webtyp.com/router"
)

var (
	ErrNoTimezone          = errors.New("appkit: App.Timezone is empty or not a known time zone — set an IANA name such as UTC")
	ErrNoLog               = errors.New("appkit: App.Log is nil — set it (log.Println) so the server's warnings are seen")
	ErrUnsupportedIndustry = errors.New("appkit: module does not support the application's industry")
)

const (
	errAgentEntityNotInApp      = "holds an entity listed in OpenToAgents; add its module or take the entity out: "
	errAgentEntityOffersNothing = "appkit: this entity is listed in OpenToAgents but offers nothing to agents; its module must set OfferedToAgents, or take it out: "
)

// NoticesPath is where the server streams each signed-in user's notices (sse.UserNotices) and where the browser
// listens to them (view.BrowserDeps.Notices).
const NoticesPath = "/notices"

// App is the whole application, the same value for the server, the Worker and the browser: web/server, web/edge and
// web/browser read it. What differs by platform lives in Backend, Server and Browser.
//
//	var App = appkit.App{Name: "Acme", TenantID: "acme", Timezone: "UTC",
//		SignIn: []auth.Mode{trustedip.Mode{Devices: staffmanager.Definition}},
//		Modules: []model.ModuleDefinition{catalog.Definition, devices.Definition}, Log: log.Println}
type App struct {
	Name      string                   // what the app is called: titles the entry screens and the chassis; the logo is docs/logo/logo.png
	TenantID  string                   // the installation: every module's tenant, the rbac project and the MCP server name
	Timezone  string                   // the installation's zone (IANA name), reaches modules as Deps.Zone / view.BrowserDeps.Zone
	Countries country.Catalog          // the default country and which come first, reaches modules as Deps.Countries / view.BrowserDeps.Countries
	Industry  model.Industry           // the business domain of the app (D1, D4-D5); modules must support it
	Roles     []model.Role             // application roles and their module uses (D3)
	SignIn    []auth.Mode              // the sign-in modes the app offers (auth.Mode values, e.g. passkey.Mode, trustedip.Mode); none = nobody enters and every guarded operation is denied
	Modules   []model.ModuleDefinition // the modules once and in order: build, migration and menu follow it; whoever provides to another goes first
	Log       func(...any)             // required: where the app writes its warnings (log.Println); nil → ErrNoLog, never silence
	// OpenToAgents is what an AI agent may use: entities whose module offers actions to agents (OfferedToAgents).
	// Each offered action becomes one tool (MCP on the server, WebMCP in the browser) that runs with the person's own
	// permissions. Empty = agents see nothing. Removing a line closes it again.
	//
	//	OpenToAgents: []*model.Definition{&servicecatalog.SpecialtyModel}
	OpenToAgents []*model.Definition
}

// AgentOperation is one action an AI agent may run: the operation and the definition of its entity.
type AgentOperation struct {
	Op     router.Operation
	Entity *model.Definition
}

// AgentOperations lists, for each entity in OpenToAgents, one operation per action it offers to agents, in order.
// It refuses an entity no module of the app holds, one that offers nothing, or one whose offer breaks a rule of
// definitioncheck: at startup, never at the call.
func (a App) AgentOperations() ([]AgentOperation, error) {
	var out []AgentOperation
	for _, def := range a.OpenToAgents {
		if def == nil {
			continue
		}
		module, ok := moduleHolding(a.Modules, def.Name)
		if !ok {
			return nil, fmt.Err("appkit: no module", "of App.Modules", errAgentEntityNotInApp, def.Name)
		}
		if def.OfferedToAgents == 0 {
			return nil, fmt.Err(errAgentEntityOffersNothing, def.Name)
		}
		if err := definitioncheck.CheckRules(*def); err != nil {
			return nil, err
		}
		for _, action := range [...]model.Action{model.Create, model.Read, model.Update, model.Delete} {
			if def.OfferedToAgents.Has(action) {
				out = append(out, AgentOperation{Op: router.Operation{Module: module, Entity: def.Name, Action: action}, Entity: def})
			}
		}
	}
	return out, nil
}

func moduleHolding(modules []model.ModuleDefinition, entity string) (string, bool) {
	for _, m := range modules {
		for _, e := range m.Entities {
			if e.Name == entity {
				return m.Name, true
			}
		}
	}
	return "", false
}
