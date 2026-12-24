package swaputil

import "context"

// The phases of an in-flight request.
const (
	PhaseQueued  = "queued"
	PhaseLoading = "loading"
	PhaseRunning = "running"
)

type phaseReporterKey struct{}

// WithPhaseReporter returns a ctx whose request reports its phase to report.
func WithPhaseReporter(ctx context.Context, report func(phase, waitingFor string)) context.Context {
	return context.WithValue(ctx, phaseReporterKey{}, report)
}

// ReportPhase tells whatever tracks the request behind ctx that it is now in
// phase. waitingFor says what holds a queued request, when known.
func ReportPhase(ctx context.Context, phase, waitingFor string) {
	if ctx == nil {
		return
	}
	if report, ok := ctx.Value(phaseReporterKey{}).(func(string, string)); ok {
		report(phase, waitingFor)
	}
}
