package app

import (
	"context"

	toolcommand "github.com/uvwt/agentdock/internal/tool/command"
)

func commandToolSpecs() []ToolSpec {
	return []ToolSpec{
		{Name: toolcommand.ToolBash, Contract: commandToolContract, Title: "Run command", Description: toolcommand.Description(), Annotations: mutatingToolAnnotations(true, true), Handler: typedToolHandler(toolcommand.ToolBash, func(ctx context.Context, r *Runtime, request toolcommand.ExecRequest) (Result, error) {
			return r.command.Exec(ctx, request)
		})},
		{Name: toolcommand.ToolSessionObserve, Contract: commandToolContract, Title: "Observe command sessions", Description: "List command sessions or inspect one session, optionally waiting for completion.", Annotations: readOnlyToolAnnotations(false), Handler: typedToolHandler(toolcommand.ToolSessionObserve, func(ctx context.Context, r *Runtime, request toolcommand.SessionObserveRequest) (Result, error) {
			return r.command.Observe(ctx, request)
		})},
		{Name: "session_act", Contract: commandToolContract, Title: "Act on command sessions", Description: "Write to or stop command sessions through a mutating session tool.", Annotations: mutatingToolAnnotations(true, true), Handler: typedToolHandler("session_act", func(_ context.Context, r *Runtime, request toolcommand.SessionActRequest) (Result, error) {
			return r.command.Act(request)
		})},
	}
}
