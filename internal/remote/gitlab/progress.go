package gitlab

import "context"

// BatchProgressFunc receives the number of work items read so far out of
// total while a batched read is running.
type BatchProgressFunc func(done, total int)

type batchProgressKey struct{}

// WithBatchProgress returns a context under which batched work item reads
// (GetManySummary, GetManyDetails, GetManyMembers) report their progress to
// fn. fn is called from the goroutine that issued the read.
func WithBatchProgress(ctx context.Context, fn BatchProgressFunc) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, batchProgressKey{}, fn)
}

func batchProgress(ctx context.Context) BatchProgressFunc {
	fn, _ := ctx.Value(batchProgressKey{}).(BatchProgressFunc)
	return fn
}
