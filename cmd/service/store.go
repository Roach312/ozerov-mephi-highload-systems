package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Roach312/ozerov-mephi-highload-systems/internal/analysis"
	"github.com/redis/go-redis/v9"
)

// Atomic insertion establishes one order across pods. The version protects the
// cache from a slower reader overwriting a newer analysis for the same stream.
var appendScript = redis.NewScript(`
redis.call('LPUSH',KEYS[1],ARGV[1])
redis.call('LTRIM',KEYS[1],0,ARGV[2])
redis.call('INCR',KEYS[2])
redis.call('DEL',KEYS[3])
return redis.call('LRANGE',KEYS[1],0,ARGV[2])
`)
var publish = redis.NewScript(`
if redis.call('GET',KEYS[1]) == ARGV[1] then
 return redis.call('SET',KEYS[2],ARGV[2],'EX',30)
end
return 'stale'
`)

type store struct{ db *redis.Client }

var errMissing = errors.New("empty stream")

func keys(stream int) []string {
	prefix := fmt.Sprintf("stream:{%d}:", stream)
	return []string{prefix + "history", prefix + "version", prefix + "cache"}
}

func calculate(rows []string) (analysis.Result, error) {
	if len(rows) == 0 {
		return analysis.Result{}, errMissing
	}
	items := make([]analysis.Sample, len(rows))
	for i, value := range rows {
		if err := json.Unmarshal([]byte(value), &items[i]); err != nil {
			return analysis.Result{}, err
		}
	}
	return analysis.Analyze(items), nil
}

func (s store) add(ctx context.Context, id int, p analysis.Sample) (analysis.Result, error) {
	payload, err := json.Marshal(p)
	if err != nil {
		return analysis.Result{}, err
	}
	rows, err := appendScript.Run(ctx, s.db, keys(id), payload, analysis.Window).StringSlice()
	if err != nil {
		return analysis.Result{}, err
	}
	return calculate(rows)
}

func (s store) latest(ctx context.Context, id int, cache bool) (analysis.Result, error) {
	k := keys(id)
	if cache {
		data, err := s.db.Get(ctx, k[2]).Bytes()
		if err == nil {
			var r analysis.Result
			if err = json.Unmarshal(data, &r); err == nil {
				cacheReads.WithLabelValues("hit").Inc()
				return r, nil
			}
		} else if !errors.Is(err, redis.Nil) {
			return analysis.Result{}, err
		}
		cacheReads.WithLabelValues("miss").Inc()
	} else {
		cacheReads.WithLabelValues("bypass").Inc()
	}
	pipe := s.db.TxPipeline()
	ver := pipe.Get(ctx, k[1])
	rows := pipe.LRange(ctx, k[0], 0, analysis.Window)
	_, err := pipe.Exec(ctx)
	if err != nil && !errors.Is(err, redis.Nil) {
		return analysis.Result{}, err
	}
	r, err := calculate(rows.Val())
	if err != nil {
		return analysis.Result{}, err
	}
	if cache {
		data, _ := json.Marshal(r)
		if err := publish.Run(ctx, s.db, k[1:], ver.Val(), data).Err(); err != nil {
			cacheErrors.Inc()
		}
	}
	return r, nil
}

func connect(addr string) store {
	return store{redis.NewClient(&redis.Options{Addr: addr, MaxRetries: -1, DialTimeout: 500 * time.Millisecond,
		ReadTimeout: time.Second, WriteTimeout: time.Second, ContextTimeoutEnabled: true})}
}
