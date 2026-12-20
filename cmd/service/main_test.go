package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Roach312/ozerov-mephi-highload-systems/internal/analysis"
	"github.com/redis/go-redis/v9"
)

func TestInvalidRequests(t *testing.T) {
	a := &app{}
	for _, body := range []string{"{}", `{"timestamp":"2026-01-01T00:00:00Z","rps":4}`, `{"timestamp":"2026-01-01T00:00:00Z","cpu":101,"rps":2}`, `{"cpu":20,"rps":0,"timestamp":"2026-01-01T00:00:00Z"} {}`, strings.Repeat("x", 2049)} {
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest("POST", "/analyze", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
}
func TestQueueFull(t *testing.T) {
	a := &app{}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest("POST", "/analyze", strings.NewReader(`{"timestamp":"2026-01-01T00:00:00Z","cpu":0,"rps":0}`)))
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}

func TestRedisWindow(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set TEST_REDIS_ADDR to a disposable instance, DB 15")
	}
	s := connect(addr)
	defer s.db.Close()
	// Keep test data isolated from the application's database.
	opt := s.db.Options()
	cfg := *opt
	cfg.DB = 15
	testStore := store{redis.NewClient(&cfg)}
	defer testStore.db.Close()
	ctx := context.Background()
	k := keys(127)
	if n, err := testStore.db.Exists(ctx, k...).Result(); err != nil || n != 0 {
		t.Fatalf("test needs unused keys: %d %v", n, err)
	}
	defer testStore.db.Del(ctx, k...)
	for i := 0; i < 60; i++ {
		_, err := testStore.add(ctx, 127, analysis.Sample{Timestamp: time.Now(), RPS: float64(i)})
		if err != nil {
			t.Fatal(err)
		}
	}
	r, err := testStore.latest(ctx, 127, true)
	if err != nil || r.Forecast != 34.5 {
		t.Fatal(r, err)
	}
	if n := testStore.db.LLen(ctx, k[0]).Val(); n != 51 {
		t.Fatal(n)
	}
	ver := testStore.db.Get(ctx, k[1]).Val()
	if v, err := testStore.latest(ctx, 127, true); err != nil || v != r {
		t.Fatal(v, err)
	}
	if _, err := testStore.add(ctx, 127, analysis.Sample{Timestamp: time.Now(), RPS: 150}); err != nil {
		t.Fatal(err)
	}
	if v := publish.Run(ctx, testStore.db, k[1:], ver, "old").Val(); v != "stale" {
		t.Fatal(v)
	}
	if testStore.db.Exists(ctx, k[2]).Val() != 0 {
		t.Fatal("stale cache")
	}
	r, err = testStore.latest(ctx, 127, false)
	if err != nil || !r.Anomaly {
		t.Fatal(r, err)
	}
	t.Log(fmt.Sprintf("rows=51 forecast=%.2f anomaly=%t stale write rejected", r.Forecast, r.Anomaly))
}
