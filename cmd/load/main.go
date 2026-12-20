// Command load schedules requests at fixed intervals, independently of replies.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/Roach312/ozerov-mephi-highload-systems/internal/analysis"
)

type result struct {
	code    int
	ms      float64
	anomaly bool
	second  int
}

func main() {
	url := flag.String("url", "http://127.0.0.1:18080/analyze", "test endpoint")
	rate := flag.Int("rps", 500, "scheduled requests per second")
	seconds := flag.Int("seconds", 300, "whole seconds")
	read := flag.Bool("read", false, "use GET on an existing stream")
	flag.Parse()
	if *rate < 1 || *seconds < 1 || *rate > 5000 || *seconds > 900 {
		flag.Usage()
		os.Exit(2)
	}
	n := *rate * *seconds
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 128, MaxConnsPerHost: 128}}
	out := make([]result, n)
	method := "POST"
	if *read {
		method = "GET"
	}
	fmt.Printf("%s %s\ntarget=%d RPS duration=%ds requests=%d\n", method, *url, *rate, *seconds, n)
	var wg sync.WaitGroup
	start := time.Now()
	fmt.Println("start", start.UTC().Format(time.RFC3339))
	jobs := make(chan int, *rate)
	for j := 0; j < 128; j++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				var body io.Reader
				if !*read {
					v := 500 + 12*math.Sin(float64(i)/8) + 4*math.Cos(float64(i)/3)
					if i%101 == 0 {
						v += 160
					}
					data, _ := json.Marshal(analysis.Sample{Timestamp: time.Now().UTC(), CPU: 56, RPS: v})
					body = bytes.NewReader(data)
				}
				req, err := http.NewRequest(method, *url, body)
				if err != nil {
					panic(err)
				}
				req.Header.Set("Content-Type", "application/json")
				before := time.Now()
				resp, err := client.Do(req)
				var r result
				if err == nil {
					r.code = resp.StatusCode
					var a analysis.Result
					b, err := io.ReadAll(resp.Body)
					resp.Body.Close()
					if err != nil || json.Unmarshal(b, &a) != nil || a.Samples == 0 {
						if r.code == 200 {
							r.code = -1
						}
					} else {
						r.anomaly = a.Anomaly
					}
				}
				r.ms = float64(time.Since(before)) / 1e6
				r.second = int(time.Since(start) / time.Second)
				out[i] = r
			}
		}()
	}
	for i := 0; i < n; i++ {
		due := start.Add(time.Duration(i) * time.Second / time.Duration(*rate))
		if d := time.Until(due); d > 0 {
			time.Sleep(d)
		}
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	elapsed := time.Since(start).Seconds()
	fmt.Println("end  ", time.Now().UTC().Format(time.RFC3339))
	byCode := map[int]int{}
	active := make([]bool, *seconds)
	var anomalies int
	var sum float64
	latency := make([]float64, 0, n)
	for _, r := range out {
		byCode[r.code]++
		if r.code != 200 {
			continue
		}
		latency = append(latency, r.ms)
		sum += r.ms
		if r.anomaly {
			anomalies++
		}
		if r.second < len(active) {
			active[r.second] = true
		}
	}
	up := 0
	for _, ok := range active {
		if ok {
			up++
		}
	}
	count := len(latency)
	fmt.Printf("http=%v errors=%d success=%.4f%% active_seconds=%d/%d\n", byCode, n-count, float64(count)*100/float64(n), up, *seconds)
	if count == 0 {
		os.Exit(1)
	}
	sort.Float64s(latency)
	q := func(p float64) float64 { return latency[int(math.Ceil(p*float64(count)))-1] }
	fmt.Printf("elapsed=%.3fs successful_rps=%.2f flagged=%d\n", elapsed, float64(count)/elapsed, anomalies)
	fmt.Printf("latency_ms avg=%.3f p50=%.3f p95=%.3f p99=%.3f max=%.3f\n", sum/float64(count), q(.5), q(.95), q(.99), q(1))
	if count != n {
		os.Exit(1)
	}
}
