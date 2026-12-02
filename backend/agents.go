package backend

import (
	"webtyp.com/agenttools"
	"webtyp.com/appkit"
	"webtyp.com/context"
	"webtyp.com/crud"
	"webtyp.com/events"
	"webtyp.com/fmt"
	"webtyp.com/mcp"
	"webtyp.com/model"
	"webtyp.com/router"
)

const errAgentNoAnswer = "the tool finished without an answer; nothing was changed by it: "

// errAgentNotPermitted is a refusal of kind model.ErrorForbidden: agenttools tells the agent, in plain words, which action
// the person may not do.
const errAgentNotPermitted model.Forbidden = "the person this agent acts for has no permission for this; an administrator can grant it in Roles"

// agentTools builds one MCP tool per action the app opened to agents (App.OpenToAgents), with webtyp.com/agenttools.
// Each call runs as the person of the MCP session, through the same crud operations a screen uses.
func agentTools(app appkit.App, authorize model.Authorizer, pub events.Publisher, ops []crud.Module) ([]mcp.Tool, error) {
	opened, err := app.AgentOperations()
	if err != nil {
		return nil, err
	}
	tools := make([]mcp.Tool, 0, len(opened))
	for _, o := range opened {
		t, err := agenttools.For(o.Op, o.Entity, app.Modules)
		if err != nil {
			return nil, err
		}
		tools = append(tools, mcp.Tool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
			Destructive: t.AsksFirst,
			Resource:    model.Resource(o.Op.Entity),
			Action:      o.Op.Action,
			Execute:     runAgentTool(t, authorize, pub, ops),
		})
	}
	return tools, nil
}

func runAgentTool(t agenttools.Tool, authorize model.Authorizer, pub events.Publisher, ops []crud.Module) func(*context.Context, mcp.Request) (*mcp.Result, error) {
	return func(ctx *context.Context, req mcp.Request) (*mcp.Result, error) {
		var userID string
		if ctx != nil {
			userID = ctx.Value(mcp.CtxKeyUserID)
		}
		caller := permittedCaller{inner: crud.LoopbackActingAs(pub, userID, ops...), authorize: authorize, userID: userID}
		var reply string
		var runErr error
		answered := false
		t.Run(req.Params.Arguments, caller, func(r string, err error) { reply, runErr, answered = r, err, true })
		switch {
		case !answered:
			return nil, fmt.Err(errAgentNoAnswer, t.Name)
		case runErr != nil:
			return nil, runErr
		}
		return mcp.Text(reply), nil
	}
}

// permittedCaller runs an operation only when the person may: a tool also reads other tables to find a record by its
// name, and each of those reads is checked as if the person asked for it.
type permittedCaller struct {
	inner     router.Caller
	authorize model.Authorizer
	userID    string
}

func (c permittedCaller) allowed(op router.Operation) bool {
	return model.Allowed(c.authorize, c.userID, model.Resource(op.Entity), op.Action)
}

func (c permittedCaller) Call(op router.Operation, args model.Encodable, into model.Decodable, done func(error)) {
	if !c.allowed(op) {
		done(errAgentNotPermitted)
		return
	}
	c.inner.Call(op, args, into, done)
}

func (c permittedCaller) Dispatch(op router.Operation, args model.Encodable) {
	if c.allowed(op) {
		c.inner.Dispatch(op, args)
	}
}
