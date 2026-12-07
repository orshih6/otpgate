package channels

import (
	"context"
	"log/slog"
)

// Console writes the code to the log instead of sending it. For development
// only: main never registers it in production, because a logged code is a
// live credential in whatever collects the logs.
type Console struct {
	Log *slog.Logger
}

func (Console) Name() string { return "console" }

func (Console) Configured() bool { return true }

func (c Console) Send(_ context.Context, m Message) (Result, error) {
	c.Log.Warn("console channel: code NOT sent, printed instead", "id", m.ID, "phone", m.To, "code", m.Code)
	return Result{}, nil
}
