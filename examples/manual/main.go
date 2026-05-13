// Command manual is the smallest possible end-to-end example: register a
// TracerProvider via arize-otel-go, emit one manual CHAIN span with an
// LLM-shaped child, then shut down so the spans flush before exit.
//
// Run with:
//
//	ARIZE_SPACE_ID=... ARIZE_API_KEY=... go run ./examples/manual
//
// Expect the trace to appear in the Arize UI under the project
// "arize-otel-go-example" within ~30 seconds.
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
		ProjectName: "arize-otel-go-example",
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

	tracer := otel.Tracer("example")

	chainCtx, chainSpan := tracer.Start(ctx, "run_agent")
	chainSpan.SetAttributes(
		attribute.String("openinference.span.kind", "CHAIN"),
		attribute.String("input.value", "What is 2 + 2?"),
		attribute.String("session.id", "demo-session"),
		attribute.String("user.id", "demo-user"),
	)

	_, llmSpan := tracer.Start(chainCtx, "llm")
	llmSpan.SetAttributes(
		attribute.String("openinference.span.kind", "LLM"),
		attribute.String("input.value", "What is 2 + 2?"),
		attribute.String("llm.model_name", "gpt-4o"),
		attribute.String("llm.provider", "openai"),
		attribute.String("llm.input_messages.0.message.role", "user"),
		attribute.String("llm.input_messages.0.message.content", "What is 2 + 2?"),
		attribute.String("llm.output_messages.0.message.role", "assistant"),
		attribute.String("llm.output_messages.0.message.content", "4"),
		attribute.String("output.value", "4"),
		attribute.Int("llm.token_count.prompt", 8),
		attribute.Int("llm.token_count.completion", 1),
		attribute.Int("llm.token_count.total", 9),
	)
	llmSpan.End()

	chainSpan.SetAttributes(attribute.String("output.value", "4"))
	chainSpan.End()

	log.Println("emitted CHAIN + LLM span; waiting for batch processor to flush…")
}
