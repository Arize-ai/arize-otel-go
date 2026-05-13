# arize-otel-go

Go helper for sending OpenTelemetry traces to [Arize](https://arize.com). Wraps the standard OTel OTLP/HTTP setup with Arize-aware defaults so you don't hand-roll ~30 lines of tracer-provider boilerplate on every service.

Go equivalent of [`arize-otel-python`](https://github.com/Arize-ai/arize-otel-python).

## Install

```bash
go get github.com/Arize-ai/arize-otel-go
```

Requires Go 1.23+.

## Quick start

```go
package main

import (
    "context"
    "log"
    "time"

    "go.opentelemetry.io/otel"
    "go.opentelemetry.io/otel/attribute"

    arizeotel "github.com/Arize-ai/arize-otel-go"
)

func main() {
    ctx := context.Background()

    tp, err := arizeotel.Register(ctx, arizeotel.Options{
        ProjectName: "my-go-service",
        // SpaceID and APIKey default to $ARIZE_SPACE_ID and $ARIZE_API_KEY.
    })
    if err != nil {
        log.Printf("register tracer: %v", err)
        return
    }
    defer func() {
        shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
        defer cancel()
        _ = tp.Shutdown(shutdownCtx)
    }()

    tracer := otel.Tracer("my-app")
    _, span := tracer.Start(ctx, "hello")
    span.SetAttributes(attribute.String("input.value", "hi"))
    span.End()
}
```

> **Critical for short-lived processes:** never call `log.Fatalf` or `os.Exit` after a span has started — they skip the deferred `tp.Shutdown(ctx)` and the in-flight spans never flush. Use `log.Printf` + `return` from `main` instead.

## Options

| Field | Default | Description |
|-------|---------|-------------|
| `SpaceID` | `$ARIZE_SPACE_ID` | Arize Space ID. Required. |
| `APIKey` | `$ARIZE_API_KEY` | Arize API key. Required. |
| `ProjectName` | `$ARIZE_PROJECT_NAME` or `"default"` | Sets the `openinference.project.name` resource attribute. |
| `Endpoint` | `$ARIZE_COLLECTOR_ENDPOINT` or `otlp.arize.com` | OTLP/HTTP collector hostname. Use `arizeotel.EndpointArizeEurope` for EU spaces. Accepts bare host or full URL. |
| `ExtraHeaders` | _none_ | Merged into the OTLP request headers alongside the required `space_id` / `api_key` headers. |
| `ExtraResourceAttributes` | _none_ | Appended to the OTel `Resource`. Common: `attribute.String("deployment.environment", "prod")`. |
| `Insecure` | `false` | Disables TLS. Only set for on-prem / local collectors. |
| `SimpleProcessor` | `false` (batched) | Use SimpleSpanProcessor instead of Batched. Useful for tests and short CLIs. |
| `SkipSetGlobal` | `false` | Skip calling `otel.SetTracerProvider`. Set if you manage the global provider yourself. |

## EU spaces

```go
arizeotel.Register(ctx, arizeotel.Options{
    Endpoint: arizeotel.EndpointArizeEurope,
})
```

## Pairs with OpenInference Go

Combine with [`openinference-go/semconv`](https://github.com/Arize-ai/openinference/tree/main/go/semconv) for typed attribute-key constants:

```go
import "github.com/Arize-ai/openinference/go/semconv"

span.SetAttributes(
    attribute.String(semconv.OpenInferenceSpanKind, semconv.SpanKindLLM),
    attribute.String(semconv.LLMModelName, "gpt-4o"),
)
```

## Examples

- [`examples/manual`](./examples/manual) — minimal CHAIN + LLM span, no LLM SDK dependency. Run with `ARIZE_SPACE_ID=… ARIZE_API_KEY=… go run ./examples/manual`.

## Status

v0.1.0 — initial release. API may evolve; pin a tag.

## License

BSD-3-Clause (matches `arize-otel-python` and the rest of the Arize SDK family).
