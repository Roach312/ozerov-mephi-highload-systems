package analysis

import (
	"math"
	"math/rand"
	"testing"
)

func TestStrictThreshold(t *testing.T) {
	x := make([]Sample, 51)
	for i := 1; i < len(x); i++ {
		x[i].RPS = 99 + 2*float64(i%2)
		x[i].CPU = 70
	}
	x[0] = Sample{RPS: 102, CPU: 20}
	r := Analyze(x)
	if !r.Ready || r.Anomaly || r.Forecast != 100.06 || r.AverageCPU != 69 {
		t.Fatalf("%+v", r)
	}
	x[0].RPS = 97.99
	if !Analyze(x).Anomaly {
		t.Fatal("missed dip")
	}
	if Analyze(x[:50]).Ready || Analyze(nil).Ready {
		t.Fatal("premature detection")
	}
}
func TestFlat(t *testing.T) {
	x := make([]Sample, 51)
	if Analyze(x).Anomaly {
		t.Fatal("constant")
	}
	x[0].RPS = 1
	if !Analyze(x).Anomaly {
		t.Fatal("step")
	}
}

// The forecast is scored before adding the labeled point. Spikes are included.
func TestSynthetic(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	var history []Sample
	var hit, fp, tp, normal, spikes int
	var ape float64
	for i := -Window; i < 10000; i++ {
		v := 500 + 16*math.Sin(float64(i)/75) + 10*rng.NormFloat64()
		spike := i >= 0 && i%101 == 0
		if spike {
			v += 150
		}
		prediction := Analyze(history).Forecast
		history = append([]Sample{{RPS: v}}, history...)
		if i < 0 {
			continue
		}
		err := math.Abs(prediction-v) / v
		ape += err
		if err <= .10 {
			hit++
		}
		flag := Analyze(history).Anomaly
		if spike {
			spikes++
			if flag {
				tp++
			}
		} else {
			normal++
			if flag {
				fp++
			}
		}
		history = history[:Window]
	}
	pct := float64(hit) / 100
	fpr := 100 * float64(fp) / float64(normal)
	t.Logf("N=10000 seed=42 window=%d tolerance=10%% hits=%d (%.2f%%) MAPE=%.2f%%", Window, hit, pct, ape/100)
	t.Logf("TP=%d/%d FP=%d/%d FPR=%.2f%%", tp, spikes, fp, normal, fpr)
	if pct <= 70 || fpr >= 10 || tp*10 < 9*spikes {
		t.Fatal("quality target missed")
	}
}
