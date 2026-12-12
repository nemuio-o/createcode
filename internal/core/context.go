package core

import "context"

type runIDKey struct{}

type stopRunIDKey struct{}

func ContextWithRunID(ctx context.Context, runID string) context.Context {
	return context.WithValue(ctx, runIDKey{}, runID)
}

func RunIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(runIDKey{}).(string); ok {
		return v
	}
	return ""
}

func ContextWithStopRunID(ctx context.Context, runID string) context.Context {
	return context.WithValue(ctx, stopRunIDKey{}, runID)
}

func StopRunIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(stopRunIDKey{}).(string); ok {
		return v
	}
	return ""
}
