// Package zap provides a log/slog bridge for go.uber.org/zap.
package zap

import (
	"log/slog"

	uzap "go.uber.org/zap"
	"go.uber.org/zap/exp/zapslog"
)

// NewHandler returns a slog.Handler backed by the given zap.Logger core.
func NewHandler(logger *uzap.Logger) slog.Handler {
	if logger == nil {
		logger = uzap.NewNop()
	}
	return zapslog.NewHandler(logger.Core())
}

// NewLogger returns a *slog.Logger backed by logger, ready for router.Logger(...).
func NewLogger(logger *uzap.Logger) *slog.Logger {
	return slog.New(NewHandler(logger))
}
