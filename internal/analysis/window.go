// Package analysis computes a causal one-step forecast from newest-first samples.
package analysis

import (
	"math"
	"time"
)

const Window = 50

type Sample struct {
	Timestamp time.Time `json:"timestamp"`
	CPU       float64   `json:"cpu"`
	RPS       float64   `json:"rps"`
}

type Result struct {
	Timestamp  time.Time `json:"timestamp"`
	Samples    int       `json:"samples"`
	Forecast   float64   `json:"forecast_rps"`
	AverageCPU float64   `json:"average_cpu"`
	Ready      bool      `json:"detector_ready"`
	Anomaly    bool      `json:"anomaly"`
}

// Analyze predicts the next RPS using the latest 50 items, including x[0].
// Detection uses only the 50 observations strictly preceding x[0].
func Analyze(x []Sample) Result {
	if len(x) == 0 {
		return Result{}
	}
	n := min(len(x), Window)
	r := Result{Timestamp: x[0].Timestamp, Samples: n}
	for _, p := range x[:n] {
		r.Forecast += p.RPS
		r.AverageCPU += p.CPU
	}
	r.Forecast /= float64(n)
	r.AverageCPU /= float64(n)
	if len(x) <= Window {
		return r
	}
	r.Ready = true
	// Welford's recurrence avoids loss of precision for near-constant input.
	var mean, m2 float64
	for i, p := range x[1 : Window+1] {
		delta := p.RPS - mean
		mean += delta / float64(i+1)
		m2 += delta * (p.RPS - mean)
	}
	sigma := math.Sqrt(math.Max(0, m2/Window))
	// For a flat baseline, any change is outside the zero-width band.
	r.Anomaly = math.Abs(x[0].RPS-mean) > 2*sigma
	return r
}
