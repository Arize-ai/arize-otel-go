package arizeotel

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

// fakeOTLPHTTPServer is a minimal stand-in for the Arize collector. It
// records every export request so tests can assert headers and exported
// span attributes.
type fakeOTLPHTTPServer struct {
	server *httptest.Server
	mu     sync.Mutex
	calls  []recordedCall
}

type recordedCall struct {
	headers     http.Header
	spans       []*tracepb.Span
	resourceKVs map[string]string
}

func newFakeOTLPHTTPServer(t *testing.T) *fakeOTLPHTTPServer {
	t.Helper()
	f := &fakeOTLPHTTPServer{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := bodyReader(t, r)
		raw, err := io.ReadAll(body)
		if err != nil {
			t.Fatalf("fakeOTLP: read body: %v", err)
		}
		var req coltracepb.ExportTraceServiceRequest
		if err := proto.Unmarshal(raw, &req); err != nil {
			t.Fatalf("fakeOTLP: unmarshal: %v", err)
		}
		call := recordedCall{
			headers:     r.Header.Clone(),
			resourceKVs: map[string]string{},
		}
		for _, rs := range req.ResourceSpans {
			if rs.Resource != nil {
				for _, kv := range rs.Resource.Attributes {
					call.resourceKVs[kv.Key] = kv.Value.GetStringValue()
				}
			}
			for _, ss := range rs.ScopeSpans {
				call.spans = append(call.spans, ss.Spans...)
			}
		}
		f.mu.Lock()
		f.calls = append(f.calls, call)
		f.mu.Unlock()

		resp := &coltracepb.ExportTraceServiceResponse{}
		out, _ := proto.Marshal(resp)
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write(out)
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeOTLPHTTPServer) endpoint(t *testing.T) string {
	u, err := url.Parse(f.server.URL)
	if err != nil {
		t.Fatalf("parse fakeOTLP url: %v", err)
	}
	return u.Host
}

func (f *fakeOTLPHTTPServer) recordedCalls() []recordedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedCall, len(f.calls))
	copy(out, f.calls)
	return out
}

func bodyReader(t *testing.T, r *http.Request) io.Reader {
	t.Helper()
	if r.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			t.Fatalf("gzip reader: %v", err)
		}
		return gz
	}
	return r.Body
}

func TestRegister_RequiredFields(t *testing.T) {
	t.Setenv(EnvSpaceID, "")
	t.Setenv(EnvAPIKey, "")
	if _, err := Register(context.Background(), Options{APIKey: "k"}); err == nil {
		t.Fatal("expected SpaceID error, got nil")
	} else if !strings.Contains(err.Error(), "SpaceID") {
		t.Fatalf("expected SpaceID error, got %v", err)
	}
	if _, err := Register(context.Background(), Options{SpaceID: "s"}); err == nil {
		t.Fatal("expected APIKey error, got nil")
	} else if !strings.Contains(err.Error(), "APIKey") {
		t.Fatalf("expected APIKey error, got %v", err)
	}
}

func TestRegister_EnvFallbacks(t *testing.T) {
	t.Setenv(EnvSpaceID, "env-space")
	t.Setenv(EnvAPIKey, "env-key")
	t.Setenv(EnvProjectName, "env-project")

	fake := newFakeOTLPHTTPServer(t)
	tp, err := Register(context.Background(), Options{
		Endpoint:        fake.endpoint(t),
		Insecure:        true,
		SimpleProcessor: true,
		SkipSetGlobal:   true,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tp.Shutdown(shutdownCtx)
	}()

	tr := tp.Tracer("test")
	_, span := tr.Start(context.Background(), "smoke")
	span.End()

	flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tp.ForceFlush(flushCtx); err != nil {
		t.Fatalf("ForceFlush: %v", err)
	}

	calls := fake.recordedCalls()
	if len(calls) == 0 {
		t.Fatal("expected at least 1 OTLP export call, got 0")
	}
	got := calls[0]

	if got.headers.Get("Space_Id") != "env-space" {
		t.Errorf("space_id header: got %q want %q", got.headers.Get("Space_Id"), "env-space")
	}
	if got.headers.Get("Api_Key") != "env-key" {
		t.Errorf("api_key header: got %q want %q", got.headers.Get("Api_Key"), "env-key")
	}
	if got.resourceKVs["openinference.project.name"] != "env-project" {
		t.Errorf("project name resource attr: got %q want %q", got.resourceKVs["openinference.project.name"], "env-project")
	}
	if got.resourceKVs["service.name"] != "env-project" {
		t.Errorf("service.name resource attr: got %q want %q", got.resourceKVs["service.name"], "env-project")
	}
	if got.resourceKVs["service.version"] != Version {
		t.Errorf("service.version resource attr: got %q want %q", got.resourceKVs["service.version"], Version)
	}
}

func TestRegister_ExplicitOptionsOverrideEnv(t *testing.T) {
	t.Setenv(EnvSpaceID, "env-space")
	t.Setenv(EnvAPIKey, "env-key")
	t.Setenv(EnvProjectName, "env-project")

	fake := newFakeOTLPHTTPServer(t)
	tp, err := Register(context.Background(), Options{
		SpaceID:         "opt-space",
		APIKey:          "opt-key",
		ProjectName:     "opt-project",
		Endpoint:        fake.endpoint(t),
		Insecure:        true,
		SimpleProcessor: true,
		SkipSetGlobal:   true,
		ExtraHeaders:    map[string]string{"x-extra": "1"},
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tp.Shutdown(shutdownCtx)
	}()

	tr := tp.Tracer("test")
	_, span := tr.Start(context.Background(), "smoke")
	span.End()

	flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := tp.ForceFlush(flushCtx); err != nil {
		t.Fatalf("ForceFlush: %v", err)
	}

	calls := fake.recordedCalls()
	if len(calls) == 0 {
		t.Fatal("expected 1 export call, got 0")
	}
	h := calls[0].headers
	if h.Get("Space_Id") != "opt-space" {
		t.Errorf("explicit space_id should override env: got %q", h.Get("Space_Id"))
	}
	if h.Get("Api_Key") != "opt-key" {
		t.Errorf("explicit api_key should override env: got %q", h.Get("Api_Key"))
	}
	if h.Get("X-Extra") != "1" {
		t.Errorf("ExtraHeaders not passed through: got %q", h.Get("X-Extra"))
	}
	if calls[0].resourceKVs["openinference.project.name"] != "opt-project" {
		t.Errorf("explicit project name should override env: got %q", calls[0].resourceKVs["openinference.project.name"])
	}
}

func TestNormaliseEndpoint(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"otlp.arize.com", "otlp.arize.com", false},
		{"https://otlp.arize.com", "otlp.arize.com", false},
		{"https://otlp.arize.com/v1", "otlp.arize.com", false},
		{"http://localhost:4318", "localhost:4318", false},
		{"  otlp.eu-west-1a.arize.com  ", "otlp.eu-west-1a.arize.com", false},
		{"", "", true},
	}
	for _, c := range cases {
		got, err := normaliseEndpoint(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("normaliseEndpoint(%q): expected error, got nil", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("normaliseEndpoint(%q): unexpected error %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("normaliseEndpoint(%q): got %q want %q", c.in, got, c.want)
		}
	}
}
