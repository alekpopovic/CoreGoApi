package server

import (
	"api.codepop.co.rs/internal/telemetry"
	"go.opentelemetry.io/otel"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

func (app *application) startTracing() (func(), error) {
	stop, err := telemetry.Start(app.configuration.Tracing, "coregoapi", app.logger)
	if err == nil && app.configuration.Tracing {
		app.tracer = otel.Tracer("coregoapi/http")
	}
	return stop, err
}
func (app *application) startSpan(r *http.Request) (*http.Request, trace.Span) {
	ctx := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
	ctx, span := app.tracer.Start(ctx, "HTTP request", trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(attribute.String("http.request.method", r.Method)))
	return r.WithContext(ctx), span
}
func finishSpan(span trace.Span, out *recordingWriter) {
	status := out.status
	if status == 0 {
		status = http.StatusOK
	}
	span.SetAttributes(attribute.Int("http.response.status_code", status))
	if status >= 500 {
		span.SetStatus(codes.Error, "server error")
	}
	span.End()
}
