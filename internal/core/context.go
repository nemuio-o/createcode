// Package core holds the execution pipelines shared by the command-line run
// path and the serve path.
package core

import "context"

type runIDKey struct{}

type stopRunIDKey struct{}

// ContextWithRunID stamps an admitted run id on the context so the executor can
// adopt it (HTTP LRO) instead of creating a new run.
func ContextWithRunID(ctx context.Context, runID string) context.Context {
	return context.WithValue(ctx, runIDKey{}, runID)
}

// RunIDFromContext returns the admitted run id stamped by ContextWithRunID.
func RunIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(runIDKey{}).(string); ok {
		return v
	}
	return ""
}

// ContextWithStopRunID keeps durable cancellation attached to a queue job
// while allowing its executor to create a separate agent Run.
func ContextWithStopRunID(ctx context.Context, runID string) context.Context {
	return context.WithValue(ctx, stopRunIDKey{}, runID)
}

// StopRunIDFromContext returns the durable run or queue-job ID used for stop
// polling, without changing which run the executor adopts.
func StopRunIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(stopRunIDKey{}).(string); ok {
		return v
	}
	return ""
}
