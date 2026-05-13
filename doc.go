// Package arizeotel is the Go helper for sending OpenTelemetry traces to
// Arize. It wraps the standard OTel OTLP/HTTP setup with Arize-aware
// defaults so callers don't have to hand-roll ~30 lines of tracer-provider
// boilerplate on every service.
//
// Typical usage:
//
//	tp, err := arizeotel.Register(ctx, arizeotel.Options{
//	    ProjectName: "my-go-service",
//	    // SpaceID and APIKey default to $ARIZE_SPACE_ID and $ARIZE_API_KEY.
//	})
//	if err != nil {
//	    log.Printf("arize tracer: %v", err)
//	    return
//	}
//	defer tp.Shutdown(ctx)
//
// After Register returns, otel.Tracer("…") yields tracers wired to Arize.
// Never call log.Fatalf after a span has started — it skips the deferred
// Shutdown and the in-flight spans never flush.
//
// This is the Go equivalent of arize-otel-python's register().
package arizeotel
