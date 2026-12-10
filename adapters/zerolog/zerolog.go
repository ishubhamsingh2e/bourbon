// Package zerolog provides a log/slog bridge for github.com/rs/zerolog.
package zerolog

import (
	"context"
	"log/slog"
	"slices"

	rzerolog "github.com/rs/zerolog"
)

// Handler adapts a zerolog.Logger to slog.Handler.
type Handler struct {
	logger rzerolog.Logger
	groups []string
	attrs  []slog.Attr
}

// NewHandler returns a slog.Handler backed by logger.
func NewHandler(logger rzerolog.Logger) *Handler {
	return &Handler{logger: logger}
}

// NewLogger returns a *slog.Logger backed by logger, ready for router.Logger(...).
func NewLogger(logger rzerolog.Logger) *slog.Logger {
	return slog.New(NewHandler(logger))
}

// Enabled reports whether the handler handles records at level.
func (h *Handler) Enabled(_ context.Context, level slog.Level) bool {
	return mapLevel(level) >= h.logger.GetLevel()
}

// Handle writes record to the underlying zerolog.Logger.
func (h *Handler) Handle(_ context.Context, record slog.Record) error {
	ev := h.logger.WithLevel(mapLevel(record.Level))
	if ev == nil {
		return nil
	}
	if !record.Time.IsZero() {
		ev = ev.Time(rzerolog.TimestampFieldName, record.Time)
	}

	target := ev
	if len(h.groups) > 0 {
		root := rzerolog.Dict()
		dict := root
		var stack []*rzerolog.Event
		for range h.groups[1:] {
			stack = append(stack, dict)
			dict = rzerolog.Dict()
		}
		for _, a := range h.attrs {
			dict = appendAttr(dict, a)
		}
		record.Attrs(func(a slog.Attr) bool {
			dict = appendAttr(dict, a)
			return true
		})
		for i := len(stack) - 1; i >= 0; i-- {
			dict = stack[i].Dict(h.groups[i+1], dict)
		}
		target = target.Dict(h.groups[0], dict)
	} else {
		for _, a := range h.attrs {
			target = appendAttr(target, a)
		}
		record.Attrs(func(a slog.Attr) bool {
			target = appendAttr(target, a)
			return true
		})
	}

	target.Msg(record.Message)
	return nil
}

// WithAttrs returns a new Handler with attrs pre-attached.
func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	cp := *h
	cp.attrs = append(slices.Clone(h.attrs), attrs...)
	return &cp
}

// WithGroup returns a new Handler with name appended to the group path.
func (h *Handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	cp := *h
	cp.groups = append(slices.Clone(h.groups), name)
	return &cp
}

func mapLevel(level slog.Level) rzerolog.Level {
	switch {
	case level < slog.LevelInfo:
		return rzerolog.DebugLevel
	case level < slog.LevelWarn:
		return rzerolog.InfoLevel
	case level < slog.LevelError:
		return rzerolog.WarnLevel
	default:
		return rzerolog.ErrorLevel
	}
}

func appendAttr(ev *rzerolog.Event, attr slog.Attr) *rzerolog.Event {
	attr.Value = attr.Value.Resolve()
	if attr.Equal(slog.Attr{}) {
		return ev
	}
	switch attr.Value.Kind() {
	case slog.KindString:
		return ev.Str(attr.Key, attr.Value.String())
	case slog.KindInt64:
		return ev.Int64(attr.Key, attr.Value.Int64())
	case slog.KindUint64:
		return ev.Uint64(attr.Key, attr.Value.Uint64())
	case slog.KindFloat64:
		return ev.Float64(attr.Key, attr.Value.Float64())
	case slog.KindBool:
		return ev.Bool(attr.Key, attr.Value.Bool())
	case slog.KindDuration:
		return ev.Dur(attr.Key, attr.Value.Duration())
	case slog.KindTime:
		return ev.Time(attr.Key, attr.Value.Time())
	case slog.KindGroup:
		groupAttrs := attr.Value.Group()
		if len(groupAttrs) == 0 {
			return ev
		}
		if attr.Key == "" {
			for _, ga := range groupAttrs {
				ev = appendAttr(ev, ga)
			}
			return ev
		}
		dict := rzerolog.Dict()
		for _, ga := range groupAttrs {
			dict = appendAttr(dict, ga)
		}
		return ev.Dict(attr.Key, dict)
	default:
		return ev.Interface(attr.Key, attr.Value.Any())
	}
}
