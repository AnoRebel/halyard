package engine

import (
	"math"
	"time"
)

const (
	rateWindow = 5 * time.Second // rolling speed looks this far back
	rateWarmup = 2 * time.Second // no speed or ETA before this much data
)

// rate turns a peer's byte counts into rolling and average speed. It is
// reset whenever the peer stops running (paused, waiting), so the average
// covers the current run only.
type rate struct {
	start   time.Time
	base    int64 // bytes already done at start (a resumed session)
	samples []rateSample
}

type rateSample struct {
	t time.Time
	n int64
}

func (r *rate) reset() { *r = rate{} }

// add records bytes done at now.
func (r *rate) add(now time.Time, bytes int64) {
	if r.start.IsZero() {
		r.start, r.base = now, bytes
	}
	r.samples = append(r.samples, rateSample{now, bytes})
	i := 0
	for i < len(r.samples)-1 && now.Sub(r.samples[i+1].t) >= rateWindow {
		i++ // keep one sample at or before the window's start
	}
	r.samples = r.samples[i:]
}

// speeds returns the rolling and average bytes per second, or ok=false
// during the warm-up.
func (r *rate) speeds(now time.Time) (rolling, average float64, ok bool) {
	if r.start.IsZero() || now.Sub(r.start) < rateWarmup || len(r.samples) < 2 {
		return 0, 0, false
	}
	first, last := r.samples[0], r.samples[len(r.samples)-1]
	if d := now.Sub(first.t).Seconds(); d > 0 {
		rolling = float64(last.n-first.n) / d
	}
	average = float64(last.n-r.base) / now.Sub(r.start).Seconds()
	return rolling, average, true
}

// average is the bytes per second over the whole run so far, warm-up or
// not (for a finished transfer).
func (r *rate) average(now time.Time) (float64, bool) {
	if r.start.IsZero() || len(r.samples) == 0 || !now.After(r.start) {
		return 0, false
	}
	return float64(r.samples[len(r.samples)-1].n-r.base) / now.Sub(r.start).Seconds(), true
}

// eta is the seconds left for remaining bytes at speed, rounded up; 0 when
// unknown.
func eta(remaining int64, speed float64) int64 {
	if remaining <= 0 || speed <= 0 {
		return 0
	}
	return int64(math.Ceil(float64(remaining) / speed))
}
