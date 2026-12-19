package trial

import "slices"

const (
	// DefaultMaxErrorIncrease is the limit for trials that set none.
	DefaultMaxErrorIncrease = 5

	// A trial is judged only with this many clients on each side, of which this
	// many of the trial must have seen errors. One broken client proves nothing.
	minClientsToStop        = 10
	minFailingClientsToStop = 5

	// stopQuantile is far stricter than that of a 95% interval, because the trial
	// is checked again and again. A single check is wrong in 0.02% of cases, and
	// about 50 checks cover a million requests.
	stopQuantile = 3.5
)

// stopChecks are the numbers of trial requests at which the trial is checked.
// Every further check needs 25% more requests, which keeps their number low.
var stopChecks = func() []uint64 {
	var checks []uint64
	for next := 20.0; next < 1e12; next *= 1.25 {
		checks = append(checks, uint64(next))
	}
	return checks
}()

// clearlyWorse reports whether the error rate of the trial exceeds that of the
// current side by more than the limit, even if chance favored the current side.
func (r *Run) clearlyWorse(trialRequests uint64) bool {
	if _, check := slices.BinarySearch(stopChecks, trialRequests); !check {
		return false
	}
	current, trial := r.sides[Current].lockedSpread(), r.sides[Trial].lockedSpread()
	if min(current.groups, trial.groups) < minClientsToStop || trial.failingGroups < minFailingClientsToStop {
		return false
	}
	difference := compare(trial, current, func(degreesOfFreedom int) float64 {
		return studentQuantile(stopQuantile, degreesOfFreedom)
	})
	return difference.Low*100 > float64(r.MaxErrorIncrease)
}

func (s *recorder) lockedSpread() spread {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spread()
}

// compare estimates how much higher the first error rate is.
func compare(first, second spread, quantile func(degreesOfFreedom int) float64) Interval {
	correlation := sharedCorrelation(first, second)
	return rateDifference(
		sample{first.rate(), first.effectiveRequests(correlation), quantile(first.groups - 1)},
		sample{second.rate(), second.effectiveRequests(correlation), quantile(second.groups - 1)},
	)
}

// studentQuantile turns a quantile of the normal distribution into that of
// Student's t, with a Cornish-Fisher expansion. From 9 degrees of freedom on it is
// within 0.5% for quantiles up to 3.5.
func studentQuantile(z float64, degreesOfFreedom int) float64 {
	v := float64(degreesOfFreedom)
	z3 := z * z * z
	z5 := z3 * z * z
	z7 := z5 * z * z
	g1 := (z3 + z) / 4
	g2 := (5*z5 + 16*z3 + 3*z) / 96
	g3 := (3*z7 + 19*z5 + 17*z3 - 15*z) / 384
	return z + g1/v + g2/(v*v) + g3/(v*v*v)
}
