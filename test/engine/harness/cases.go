package harness

import "time"

// Case is one ground-truth scenario with irregular firing condition windows.
type Case struct {
	Name        string
	Group       string
	Interval    time.Duration
	For         time.Duration
	Keep        time.Duration
	Severity    string
	Metric      string // gauge; 0 = condition true
	Series      []SeriesSpec
	RestartGaps [][2]time.Duration // offsets from window start
	// WantMaterial: expect recommendation with meaningful reduction when analyzed.
	WantMaterial bool
	KindHint     string // for|keep|none|always
}

// SeriesSpec defines condition-true windows for one output series.
type SeriesSpec struct {
	Labels  map[string]string
	Windows [][2]time.Duration // condition-true [start,end) offsets from window start
}

// BuildCases returns the lean engine regression set (core noise patterns only).
func BuildCases(window time.Duration) []Case {
	var cases []Case

	// MatRaiseFor: existing for=1m, irregular shorts — partial reduction at for=2m, not silence.
	cases = append(cases, Case{
		Name: "MatRaiseFor", Group: "g.1m", Interval: time.Minute,
		For: time.Minute, Metric: "qa_mat_raise", Severity: "warning",
		WantMaterial: true, KindHint: "for",
		Series: []SeriesSpec{{
			Labels:  map[string]string{"instance": "db0"},
			Windows: irregularShort(window, 180*time.Second, 90*time.Minute, 3*time.Hour),
		}, {
			Labels:  map[string]string{"instance": "db1"},
			Windows: shift(irregularShort(window, 150*time.Second, 2*time.Hour, 4*time.Hour), 10*time.Minute),
		}},
	})

	// Flap + short recovery gaps — keep_firing_for win.
	cases = append(cases, Case{
		Name: "MatFlapKeep", Group: "g.fast", Interval: 15 * time.Second,
		For: 0, Metric: "qa_mat_flap", Severity: "warning",
		WantMaterial: true, KindHint: "keep",
		Series: []SeriesSpec{
			{Labels: map[string]string{"instance": "a"}, Windows: every(window, 7*time.Minute, 5*time.Minute)},
			{Labels: map[string]string{"instance": "b"}, Windows: shift(every(window, 7*time.Minute, 5*time.Minute), 40*time.Second)},
		},
	})

	cases = append(cases, Case{
		Name: "MatBlips", Group: "g.fast", Interval: 15 * time.Second,
		For: 0, Metric: "qa_mat_blip", Severity: "warning",
		WantMaterial: true, KindHint: "keep",
		Series: []SeriesSpec{{
			Labels:  map[string]string{"instance": "blip"},
			Windows: every(window, 4*time.Minute, 90*time.Second),
		}},
	})

	// Multi-series staggered (8 series).
	ss := make([]SeriesSpec, 8)
	base := every(window, 6*time.Minute, 3*time.Minute)
	for i := 0; i < 8; i++ {
		ss[i] = SeriesSpec{
			Labels:  map[string]string{"instance": "m" + itoa(i)},
			Windows: shift(base, time.Duration(i)*55*time.Second),
		}
	}
	cases = append(cases, Case{
		Name: "MatMultiSeries", Group: "g.1m", Interval: time.Minute,
		For: 0, Metric: "qa_mat_multi", Severity: "warning",
		WantMaterial: true, KindHint: "keep",
		Series: ss,
	})

	// Slow 5m eval — episode glue must use interval, not over-count.
	cases = append(cases, Case{
		Name: "MatSlowEval", Group: "g.5m", Interval: 5 * time.Minute,
		For: 0, Metric: "qa_mat_slow", Severity: "warning",
		WantMaterial: true, KindHint: "for",
		Series: []SeriesSpec{{
			Labels:  map[string]string{"instance": "slow"},
			Windows: mixedDurations(window),
		}},
	})

	// keep with existing for — short offs between long fires.
	cases = append(cases, Case{
		Name: "MatForAndKeep", Group: "g.1m", Interval: time.Minute,
		For: time.Minute, Keep: 0, Metric: "qa_mat_fk", Severity: "warning",
		WantMaterial: true, KindHint: "keep",
		Series: []SeriesSpec{{
			Labels:  map[string]string{"pod": "x"},
			Windows: every(window, 5*time.Minute, 3*time.Minute),
		}, {
			Labels:  map[string]string{"pod": "y"},
			Windows: shift(every(window, 5*time.Minute, 3*time.Minute), time.Minute),
		}},
	})

	cases = append(cases, Case{
		Name: "CtrlAlways", Group: "g.1m", Interval: time.Minute,
		For: 0, Metric: "qa_ctrl_always", Severity: "critical",
		WantMaterial: false, KindHint: "always",
		Series: []SeriesSpec{{
			Labels:  map[string]string{"instance": "disk"},
			Windows: [][2]time.Duration{{0, window}},
		}},
	})

	// Existing keep=5m on 4m on / 8m off — must NEVER suggest weaker keep (FreshHasKeep bug).
	cases = append(cases, Case{
		Name: "FreshHasKeep", Group: "g.1m", Interval: time.Minute,
		For: 0, Keep: 5 * time.Minute, Metric: "qa_fresh_haskeep", Severity: "warning",
		WantMaterial: false, KindHint: "none",
		Series: []SeriesSpec{{
			Labels:  map[string]string{"queue": "jobs"},
			Windows: every(window, 12*time.Minute, 4*time.Minute),
		}},
	})

	// Existing keep with irregular offs — candidate must be > existing keep if any.
	cases = append(cases, Case{
		Name: "FreshKeepIrreg", Group: "g.1m", Interval: time.Minute,
		For: 0, Keep: 2 * time.Minute, Metric: "qa_fresh_keep_irreg", Severity: "warning",
		WantMaterial: true, KindHint: "keep",
		Series: []SeriesSpec{{
			Labels:  map[string]string{"job": "batch"},
			Windows: irregularShort(window, 3*time.Minute, 4*time.Minute, 12*time.Minute),
		}},
	})

	// Existing for+keep — strip both before suggesting a stronger keep.
	cases = append(cases, Case{
		Name: "FreshHasBoth", Group: "g.1m", Interval: time.Minute,
		For: time.Minute, Keep: 3 * time.Minute, Metric: "qa_fresh_both", Severity: "warning",
		WantMaterial: true, KindHint: "keep",
		Series: []SeriesSpec{{
			Labels:  map[string]string{"shard": "s0"},
			Windows: every(window, 15*time.Minute, 6*time.Minute),
		}},
	})

	return cases
}

func every(window, period, on time.Duration) [][2]time.Duration {
	var out [][2]time.Duration
	for t := time.Duration(0); t+on <= window; t += period {
		out = append(out, [2]time.Duration{t, t + on})
	}
	return out
}

func shift(w [][2]time.Duration, d time.Duration) [][2]time.Duration {
	out := make([][2]time.Duration, 0, len(w))
	for _, x := range w {
		out = append(out, [2]time.Duration{x[0] + d, x[1] + d})
	}
	return out
}

func irregularShort(window, on, gapMin, gapMax time.Duration) [][2]time.Duration {
	var out [][2]time.Duration
	t := 30 * time.Minute
	i := 0
	for t+on < window {
		out = append(out, [2]time.Duration{t, t + on})
		g := gapMin + time.Duration((i*37)%int((gapMax-gapMin)/time.Second))*time.Second
		t += on + g
		i++
	}
	return out
}

func mixedDurations(window time.Duration) [][2]time.Duration {
	var out [][2]time.Duration
	t := time.Duration(0)
	pattern := []time.Duration{90 * time.Second, 4 * time.Minute, 12 * time.Minute, 45 * time.Second, 8 * time.Minute}
	gaps := []time.Duration{20 * time.Minute, 90 * time.Minute, 3 * time.Hour, 15 * time.Minute, 2 * time.Hour}
	i := 0
	for t < window {
		on := pattern[i%len(pattern)]
		g := gaps[i%len(gaps)]
		if t+on > window {
			break
		}
		out = append(out, [2]time.Duration{t, t + on})
		t += on + g
		i++
	}
	return out
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [16]byte
	n := len(b)
	for i > 0 {
		n--
		b[n] = byte('0' + i%10)
		i /= 10
	}
	return string(b[n:])
}
