package trial

// Requests of one client are not independent: a client with a broken account or
// an old app may fail every request. The interval therefore counts how much each
// client contributed. Clients are hashed into a fixed number of groups, so memory
// stays bounded. With fewer clients than groups, a group is almost always one
// client; with more, a group holds several, which loses little.
const clientGroups = 4096

type clientGroup struct {
	requests uint64 // judged requests, without those the client gave up
	errors   uint64
}

// spread describes how errors are spread over the clients of one side.
type spread struct {
	requests, errors float64
	// residuals is the sum of squared differences between each group's errors and
	// what the side's rate predicts for it.
	residuals float64
	// squaredSizes is the sum of the squared number of requests per group.
	squaredSizes float64
	groups       int // groups with at least one request
}

func (s *recorder) spread() spread {
	result := spread{requests: float64(s.requests - s.clientsGone), errors: float64(s.errors.Total())}
	if result.requests == 0 {
		return result
	}
	rate := result.errors / result.requests
	for _, g := range s.groups {
		if g.requests == 0 {
			continue
		}
		size := float64(g.requests)
		difference := float64(g.errors) - rate*size
		result.residuals += difference * difference
		result.squaredSizes += size * size
		result.groups++
	}
	return result
}

func (s spread) rate() float64 {
	return s.errors / s.requests
}

// binomialVariance is what the residuals would be if requests were independent.
func (s spread) binomialVariance() float64 {
	r := s.rate()
	return r * (1 - r) * s.requests
}

// ownDesignEffect is how much the variance of the side's error rate exceeds that
// of independent requests, judged from the side alone. It cannot be judged
// without errors.
func (s spread) ownDesignEffect() float64 {
	if s.groups < 2 {
		return s.requests // one client: everything is one observation
	}
	independent := s.binomialVariance()
	if independent == 0 {
		return 1
	}
	observed := float64(s.groups) / float64(s.groups-1) * s.residuals
	return max(observed/independent, 1)
}

// sharedCorrelation estimates, from both sides together, how similar the
// results of one client's requests are: 0 if independent, 1 if a client either
// fails every request or none. Both sides serve the same kind of clients, so a
// side without errors still gets a sensible value from the other.
func sharedCorrelation(a, b spread) float64 {
	var excess, possible float64
	for _, s := range []spread{a, b} {
		if s.requests == 0 {
			continue
		}
		r := s.rate()
		excess += s.residuals - s.binomialVariance()
		possible += r * (1 - r) * (s.squaredSizes - s.requests)
	}
	if possible <= 0 {
		return 0
	}
	return min(max(excess/possible, 0), 1)
}

// effectiveRequests is the number of independent requests that would carry as
// much information as the side's requests. The more cautious of the two
// estimates wins.
func (s spread) effectiveRequests(correlation float64) float64 {
	averageGroupSize := s.squaredSizes / s.requests
	shared := 1 + correlation*(averageGroupSize-1)
	return s.requests / max(shared, s.ownDesignEffect())
}

// quantile975 returns the 97.5% quantile of Student's t distribution. With few
// clients, the spread itself is uncertain, which t accounts for.
func quantile975(degreesOfFreedom int) float64 {
	table := [...]float64{
		12.706, 4.303, 3.182, 2.776, 2.571, 2.447, 2.365, 2.306, 2.262, 2.228,
		2.201, 2.179, 2.160, 2.145, 2.131, 2.120, 2.110, 2.101, 2.093, 2.086,
		2.080, 2.074, 2.069, 2.064, 2.060, 2.056, 2.052, 2.048, 2.045, 2.042,
	}
	df := max(degreesOfFreedom, 1)
	if df <= len(table) {
		return table[df-1]
	}
	// Cornish-Fisher expansion, accurate to 0.001 from here on.
	const z = normalQuantile975
	v := float64(df)
	z3 := z * z * z
	z5 := z3 * z * z
	z7 := z5 * z * z
	g1 := (z3 + z) / 4
	g2 := (5*z5 + 16*z3 + 3*z) / 96
	g3 := (3*z7 + 19*z5 + 17*z3 - 15*z) / 384
	return z + g1/v + g2/(v*v) + g3/(v*v*v)
}
