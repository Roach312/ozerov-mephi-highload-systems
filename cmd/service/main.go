package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/Roach312/ozerov-mephi-highload-systems/internal/analysis"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	events      = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_events_total", Help: "Accepted observations."})
	anomalies   = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_anomalies_total", Help: "Observations outside two sigma."})
	eligible    = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_scored_total", Help: "Observations after warm-up."})
	cacheReads  = promauto.NewCounterVec(prometheus.CounterOpts{Name: "telemetry_cache_reads_total", Help: "Summary reads."}, []string{"result"})
	cacheErrors = promauto.NewCounter(prometheus.CounterOpts{Name: "telemetry_cache_errors_total", Help: "Failed cache writes."})
	duration    = promauto.NewHistogramVec(prometheus.HistogramOpts{Name: "telemetry_duration_seconds", Help: "HTTP handler duration.", Buckets: []float64{.00025, .0005, .001, .002, .003, .005, .01, .02, .03, .05, .1, .25, .5, 1, 2}}, []string{"method", "code"})
)

type answer struct {
	result analysis.Result
	err    error
}
type job struct {
	ctx    context.Context
	stream int
	sample analysis.Sample
	done   chan answer
}
type app struct {
	store
	jobs chan job
}

func (a *app) worker() {
	for j := range a.jobs {
		r, err := a.add(j.ctx, j.stream, j.sample)
		if err == nil {
			events.Inc()
			if r.Ready {
				eligible.Inc()
			}
			if r.Anomaly {
				anomalies.Inc()
			}
		}
		j.done <- answer{r, err}
	}
}

func readSample(w http.ResponseWriter, r *http.Request) (analysis.Sample, bool) {
	var v struct {
		Timestamp time.Time `json:"timestamp"`
		CPU       *float64  `json:"cpu"`
		RPS       *float64  `json:"rps"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil || d.Decode(&struct{}{}) != io.EOF || v.Timestamp.IsZero() || v.CPU == nil || v.RPS == nil ||
		*v.CPU < 0 || *v.CPU > 100 || *v.RPS < 0 || *v.RPS > 1e12 {
		return analysis.Sample{}, false
	}
	return analysis.Sample{Timestamp: v.Timestamp, CPU: *v.CPU, RPS: *v.RPS}, true
}

func (a *app) analyze(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	code := http.StatusOK
	defer func() { duration.WithLabelValues(r.Method, strconv.Itoa(code)).Observe(time.Since(start).Seconds()) }()
	fail := func(status int, msg string) { code = status; http.Error(w, msg, status) }
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	var id int
	q := r.URL.Query()
	if q.Has("stream") {
		n, err := strconv.Atoi(q.Get("stream"))
		if err != nil || n < 0 || n >= 128 {
			fail(400, "stream must be 0..127")
			return
		}
		id = n
	}
	var reply answer
	if r.Method == http.MethodPost {
		v, ok := readSample(w, r)
		if !ok {
			fail(400, "expected timestamp, cpu (0..100), rps (0..1e12)")
			return
		}
		j := job{ctx, id, v, make(chan answer, 1)}
		select {
		case a.jobs <- j:
		default:
			fail(503, "queue full")
			return
		}
		select {
		case reply = <-j.done:
		case <-ctx.Done():
			fail(504, "analysis timed out")
			return
		}
	} else {
		reply.result, reply.err = a.latest(ctx, id, q.Get("cache") != "off")
	}
	if errors.Is(reply.err, errMissing) {
		fail(404, "stream is empty")
		return
	}
	if reply.err != nil {
		fail(503, "storage unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply.result)
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /analyze", a.analyze)
	mux.HandleFunc("GET /analyze", a.analyze)
	mux.Handle("GET /metrics", promhttp.Handler())
	mux.HandleFunc("GET /live", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
		defer cancel()
		if a.db.Ping(ctx).Err() != nil {
			http.Error(w, "redis unavailable", 503)
			return
		}
		w.WriteHeader(200)
	})
	return mux
}

func main() {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	a := &app{connect(addr), make(chan job, 256)}
	defer a.db.Close()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	var workers sync.WaitGroup
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() { defer workers.Done(); a.worker() }()
	}
	if os.Getenv("PPROF") == "1" {
		go func() {
			log.Print((&http.Server{Addr: "127.0.0.1:6060", ReadHeaderTimeout: 2 * time.Second}).ListenAndServe())
		}()
	}
	srv := &http.Server{Addr: ":8080", Handler: a.routes(), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	log.Print("listening :8080, workers=8, window=50")
	<-ctx.Done()
	drain, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil {
		log.Print(err)
		return
	}
	close(a.jobs)
	workers.Wait()
}
