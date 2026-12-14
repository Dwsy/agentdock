package command

import (
	"context"
	"strings"
)

const maxSessionObserveWaitSeconds = 45

// Observe lists sessions or inspects one session, optionally waiting for it to finish.
func (s *Service) Observe(ctx context.Context, request SessionObserveRequest) (Result, error) {
	if request.WaitSeconds < 0 || request.WaitSeconds > maxSessionObserveWaitSeconds {
		return nil, toolErrorDetails("INVALID_ARGUMENT", "wait_seconds must be between 0 and 45", "validation", map[string]any{"wait_seconds": request.WaitSeconds})
	}
	action := strings.ToLower(strings.TrimSpace(request.Action))
	if action == "" {
		action = "list"
	}
	switch action {
	case "list":
		return s.listSessions()
	case "status":
		return s.sessionStatus(ctx, request)
	default:
		return nil, toolErrorDetails("INVALID_ACTION", "unsupported session_observe action", "validation", map[string]any{"action": request.Action, "allowed": []string{"list", "status"}})
	}
}

func (s *Service) Act(request SessionActRequest) (Result, error) {
	action := strings.ToLower(strings.TrimSpace(request.Action))
	switch action {
	case "write":
		return s.writeStdin(request)
	case "kill":
		return s.killSession(request)
	case "kill_all":
		return s.killAll()
	default:
		return nil, toolErrorDetails("INVALID_ACTION", "unsupported session_act action", "validation", map[string]any{"action": request.Action, "allowed": []string{"write", "kill", "kill_all"}})
	}
}
