package apptest

import (
	"context"
	"sync"

	"github.com/Jonathan-A-White/millwright/application"
)

var (
	_ application.BatchMetrics  = (*FakeBatchMetrics)(nil)
	_ application.ShadowRecords = (*FakeBatchMetrics)(nil)
)

// FakeBatchMetrics is the batch lines of metrics/factory.jsonl, and those of the
// shadow runs, in memory. It is safe for use by several goroutines at once.
type FakeBatchMetrics struct {
	mu      sync.Mutex
	kept    []application.BatchMetric
	shadows []application.ShadowRecord
}

// Shadows implements application.ShadowRecords.
func (f *FakeBatchMetrics) Shadows(context.Context) ([]application.ShadowRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]application.ShadowRecord(nil), f.shadows...), nil
}

// AppendShadow implements application.ShadowRecords.
func (f *FakeBatchMetrics) AppendShadow(_ context.Context, record application.ShadowRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shadows = append(f.shadows, record)
	return nil
}

// Batches implements application.BatchHistory.
func (f *FakeBatchMetrics) Batches(context.Context) ([]application.BatchMetric, error) {
	return f.All(), nil
}

// AppendBatch implements application.BatchMetrics.
func (f *FakeBatchMetrics) AppendBatch(_ context.Context, metric application.BatchMetric) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kept = append(f.kept, metric)
	return nil
}

// All is what was kept, oldest first.
func (f *FakeBatchMetrics) All() []application.BatchMetric {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]application.BatchMetric(nil), f.kept...)
}
