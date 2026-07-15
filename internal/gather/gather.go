package gather

import (
	"context"
	"fmt"
	"io"
)

// Gatherer collects context from a single external source.
type Gatherer interface {
	Gather(ctx context.Context) (*Result, error)
}

// Result holds gathered context from one source.
type Result struct {
	Source string
	Data   string
}

// GatherAll runs all gatherers and returns results from those that succeed.
// Failed gatherers produce a warning on w and are skipped.
func GatherAll(ctx context.Context, w io.Writer, gatherers ...Gatherer) []Result {
	var results []Result
	for _, g := range gatherers {
		r, err := g.Gather(ctx)
		if err != nil {
			fmt.Fprintf(w, "Warning: %v\n", err)
			continue
		}
		if r == nil || r.Data == "" {
			continue
		}
		results = append(results, *r)
	}
	return results
}
