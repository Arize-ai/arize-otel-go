package arizeotel

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconvotel "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Default Arize OTLP/HTTP endpoint hostnames. The OTLP HTTP exporter takes
// a bare hostname (no scheme, no path) via WithEndpoint.
const (
	EndpointArize       = "otlp.arize.com"
	EndpointArizeEurope = "otlp.eu-west-1a.arize.com"
)

// Environment variable names recognised by Register.
const (
	EnvSpaceID      = "ARIZE_SPACE_ID"
	EnvAPIKey       = "ARIZE_API_KEY"
	EnvProjectName  = "ARIZE_PROJECT_NAME"
	EnvEndpoint     = "ARIZE_COLLECTOR_ENDPOINT"
	defaultProject  = "default"
	projectNameAttr = "openinference.project.name"
)

// Options configure the Register call. Empty string fields fall back to the
// matching ARIZE_* environment variable (and then to documented defaults).
type Options struct {
	// SpaceID is the Arize Space ID. Required (via field or $ARIZE_SPACE_ID).
	SpaceID string
	// APIKey is the Arize API key. Required (via field or $ARIZE_API_KEY).
	APIKey string
	// ProjectName is the project to associate spans with. Defaults to
	// "default" if empty and $ARIZE_PROJECT_NAME is unset.
	ProjectName string
	// Endpoint is the Arize OTLP/HTTP collector hostname. Defaults to
	// EndpointArize (US). Use EndpointArizeEurope for EU spaces. Accepts
	// either a bare hostname ("otlp.arize.com") or a full URL
	// ("https://otlp.arize.com") — the scheme and path are stripped.
	Endpoint string
	// ExtraHeaders are merged into the OTLP/HTTP request headers alongside
	// the required space_id and api_key headers. Use this to set custom
	// routing headers or for on-prem deployments.
	ExtraHeaders map[string]string
	// ExtraResourceAttributes are merged into the OTel Resource alongside
	// the required project-name attribute. Common additions: deployment
	// environment, host metadata, build SHA. Values provided here override
	// the defaults Register sets for service.name and service.version.
	ExtraResourceAttributes []attribute.KeyValue
	// Insecure disables TLS on the OTLP/HTTP exporter. Default false. Only
	// set true for on-prem or local collectors.
	Insecure bool
	// SimpleProcessor uses SimpleSpanProcessor instead of BatchSpanProcessor.
	// Default false (batched). Useful for tests and CLIs where you want
	// every span flushed immediately.
	SimpleProcessor bool
	// SkipSetGlobal omits calling otel.SetTracerProvider on the returned
	// TracerProvider. Default false (the provider becomes the global one).
	SkipSetGlobal bool
}

// Register configures an OpenTelemetry TracerProvider that exports spans to
// Arize via OTLP/HTTP, registers it as the global TracerProvider, and
// returns it so the caller can defer tp.Shutdown(ctx) to flush buffered
// spans before exit.
//
// Callers should ALWAYS defer tp.Shutdown — for CLI/script processes,
// dropping this defer means batched spans never flush and traces never
// appear in Arize.
func Register(ctx context.Context, opts Options) (*sdktrace.TracerProvider, error) {
	spaceID := firstNonEmpty(opts.SpaceID, os.Getenv(EnvSpaceID))
	apiKey := firstNonEmpty(opts.APIKey, os.Getenv(EnvAPIKey))
	if spaceID == "" {
		return nil, fmt.Errorf("arizeotel: SpaceID is required (set Options.SpaceID or $%s)", EnvSpaceID)
	}
	if apiKey == "" {
		return nil, fmt.Errorf("arizeotel: APIKey is required (set Options.APIKey or $%s)", EnvAPIKey)
	}
	projectName := firstNonEmpty(opts.ProjectName, os.Getenv(EnvProjectName), defaultProject)

	endpoint, err := normaliseEndpoint(firstNonEmpty(opts.Endpoint, os.Getenv(EnvEndpoint), EndpointArize))
	if err != nil {
		return nil, fmt.Errorf("arizeotel: invalid endpoint: %w", err)
	}

	headers := make(map[string]string, len(opts.ExtraHeaders)+2)
	for k, v := range opts.ExtraHeaders {
		headers[k] = v
	}
	// Required auth headers always win — never let ExtraHeaders blank them.
	headers["space_id"] = spaceID
	headers["api_key"] = apiKey

	exporterOpts := []otlptracehttp.Option{
		otlptracehttp.WithEndpoint(endpoint),
		otlptracehttp.WithHeaders(headers),
	}
	if opts.Insecure {
		exporterOpts = append(exporterOpts, otlptracehttp.WithInsecure())
	}

	exporter, err := otlptrace.New(ctx, otlptracehttp.NewClient(exporterOpts...))
	if err != nil {
		return nil, fmt.Errorf("arizeotel: build OTLP exporter: %w", err)
	}

	resAttrs := []attribute.KeyValue{
		attribute.String(projectNameAttr, projectName),
		semconvotel.ServiceName(projectName),
		semconvotel.ServiceVersion(Version),
	}
	resAttrs = append(resAttrs, opts.ExtraResourceAttributes...)
	res, err := resource.New(ctx, resource.WithAttributes(resAttrs...))
	if err != nil {
		return nil, fmt.Errorf("arizeotel: build resource: %w", err)
	}

	var processor sdktrace.SpanProcessor
	if opts.SimpleProcessor {
		processor = sdktrace.NewSimpleSpanProcessor(exporter)
	} else {
		processor = sdktrace.NewBatchSpanProcessor(exporter)
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(processor),
		sdktrace.WithResource(res),
	)
	if !opts.SkipSetGlobal {
		otel.SetTracerProvider(tp)
	}
	return tp, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// normaliseEndpoint strips an http(s) scheme and any path so callers can
// pass either "otlp.arize.com" or "https://otlp.arize.com/v1" — both shapes
// land in our docs and the OTLP/HTTP exporter only accepts the host.
func normaliseEndpoint(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty endpoint")
	}
	if !strings.Contains(raw, "://") {
		return raw, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Host == "" {
		return "", fmt.Errorf("endpoint has no host: %q", raw)
	}
	return u.Host, nil
}
