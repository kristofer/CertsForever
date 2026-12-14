// Package obs holds CertsForever's observability plumbing: request IDs,
// log correlation and OpenTelemetry setup.
package obs

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// requestIDKey is the context key for the request ID.
type requestIDKey struct{}

// WithRequestID returns a copy of ctx carrying the request ID id.
//
// Parameters: ctx is the parent context; id is the request ID to attach.
// Returns the derived context. It never fails.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestID returns the request ID carried by ctx.
//
// Parameters: ctx is any context. Returns the ID, or "" when ctx carries
// none. It never fails.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// logOp is one With call to replay on the wrapped handler: attrs when
// group is empty, otherwise a group to open.
type logOp struct {
	group string
	attrs []slog.Attr
}

// logHandler adds version, request and trace IDs to every record. It keeps
// the With calls made on it as a list and replays them on top of the IDs,
// so the IDs stay top-level fields even inside a group.
type logHandler struct {
	base    slog.Handler
	version string
	ops     []logOp
}

// NewLogHandler wraps next so every record gets a version field and, when
// the context carries them, request_id, trace_id and span_id fields.
//
// Parameters: next is the handler that formats and writes records; version
// is the build version to stamp on every line. Returns the wrapping
// handler. It never fails.
func NewLogHandler(next slog.Handler, version string) slog.Handler {
	return &logHandler{base: next, version: version}
}

// Enabled reports whether the wrapped handler handles records at level.
//
// Parameters: ctx is the logging context; level is the record's level.
// Returns true when the record would be written.
func (h *logHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.base.Enabled(ctx, level)
}

// Handle writes r through the wrapped handler with the ID fields added.
//
// Parameters: ctx carries the request and trace IDs, if any; r is the
// record. Returns the wrapped handler's error.
func (h *logHandler) Handle(ctx context.Context, r slog.Record) error {
	ids := []slog.Attr{slog.String("version", h.version)}
	if id := RequestID(ctx); id != "" {
		ids = append(ids, slog.String("request_id", id))
	}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		ids = append(ids, slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()))
	}
	next := h.base.WithAttrs(ids)
	for _, op := range h.ops {
		if op.group != "" {
			next = next.WithGroup(op.group)
		} else {
			next = next.WithAttrs(op.attrs)
		}
	}
	return next.Handle(ctx, r)
}

// WithAttrs returns a handler that adds attrs to every record.
//
// Parameters: attrs are the attributes to add. Returns the new handler.
func (h *logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return h.with(logOp{attrs: attrs})
}

// WithGroup returns a handler that nests later attributes under name.
//
// Parameters: name is the group name; "" returns h unchanged. Returns the
// new handler.
func (h *logHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return h.with(logOp{group: name})
}

// with returns a copy of h with op appended to its replay list.
//
// Parameters: op is the With call to record. Returns the new handler.
func (h *logHandler) with(op logOp) slog.Handler {
	ops := make([]logOp, len(h.ops), len(h.ops)+1)
	copy(ops, h.ops)
	return &logHandler{base: h.base, version: h.version, ops: append(ops, op)}
}
