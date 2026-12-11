package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type ctxKey string

const (
	ctxUserIDKey      ctxKey = "log_user_id"
	ctxJobIDKey       ctxKey = "log_job_id"
	ctxInterviewIDKey ctxKey = "log_interview_id"
)

// WithLogIDs attaches safe correlation IDs (never PII/transcripts) to ctx for slog.
func WithLogIDs(ctx context.Context, userID, jobID, interviewID string) context.Context {
	if userID != "" {
		ctx = context.WithValue(ctx, ctxUserIDKey, userID)
	}
	if jobID != "" {
		ctx = context.WithValue(ctx, ctxJobIDKey, jobID)
	}
	if interviewID != "" {
		ctx = context.WithValue(ctx, ctxInterviewIDKey, interviewID)
	}
	return ctx
}

// Telemetry holds OTLP trace and metric providers for graceful shutdown.
type Telemetry struct {
	tracerProvider *sdktrace.TracerProvider
	meterProvider  *sdkmetric.MeterProvider
}

// Setup configures W3C TraceContext propagation and OTLP push exporters when otlpEndpoint is set.
// Trace sampling is fixed at 10% (ParentBased(TraceIDRatioBased(0.10))). No /metrics endpoint is exposed.
func Setup(ctx context.Context, serviceName, otlpEndpoint string) (*Telemetry, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	if otlpEndpoint == "" {
		return &Telemetry{}, nil
	}
	if serviceName == "" {
		serviceName = "intraview-api"
	}

	res := resource.NewWithAttributes("", attribute.String("service.name", serviceName))

	traceExp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(traceExp),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(0.10))),
	)
	otel.SetTracerProvider(tp)

	metricExp, err := otlpmetrichttp.New(ctx)
	if err != nil {
		_ = tp.Shutdown(ctx)
		return nil, err
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp, sdkmetric.WithInterval(30*time.Second))),
		sdkmetric.WithResource(res),
	)
	otel.SetMeterProvider(mp)

	return &Telemetry{
		tracerProvider: tp,
		meterProvider:  mp,
	}, nil
}

// Shutdown flushes and closes OTLP providers.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	if t == nil {
		return nil
	}
	var errs error
	if t.tracerProvider != nil {
		errs = errors.Join(errs, t.tracerProvider.Shutdown(ctx))
	}
	if t.meterProvider != nil {
		errs = errors.Join(errs, t.meterProvider.Shutdown(ctx))
	}
	return errs
}

// NewLogger returns a JSON slog.Logger that enriches records with trace_id, span_id, and safe IDs from context.
func NewLogger(level slog.Level) *slog.Logger {
	base := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	return slog.New(&contextHandler{next: base})
}

type contextHandler struct {
	next slog.Handler
}

func (h *contextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if spanCtx := trace.SpanContextFromContext(ctx); spanCtx.IsValid() {
		r.AddAttrs(
			slog.String("trace_id", spanCtx.TraceID().String()),
			slog.String("span_id", spanCtx.SpanID().String()),
		)
	}
	if v, ok := ctx.Value(ctxUserIDKey).(string); ok && v != "" {
		r.AddAttrs(slog.String("user_id", v))
	}
	if v, ok := ctx.Value(ctxJobIDKey).(string); ok && v != "" {
		r.AddAttrs(slog.String("job_id", v))
	}
	if v, ok := ctx.Value(ctxInterviewIDKey).(string); ok && v != "" {
		r.AddAttrs(slog.String("interview_id", v))
	}
	return h.next.Handle(ctx, r)
}

func (h *contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &contextHandler{next: h.next.WithAttrs(attrs)}
}

func (h *contextHandler) WithGroup(name string) slog.Handler {
	return &contextHandler{next: h.next.WithGroup(name)}
}
