package govern

import "math"

// binom is the distribution of successes in n trials of chance p: binom(n, p)[k] is the chance of exactly k.
func binom(n int, p float64) []float64 {
	if n < 0 {
		n = 0
	}
	out := make([]float64, n+1)
	switch {
	case p <= 0:
		out[0] = 1
		return out
	case p >= 1:
		out[n] = 1
		return out
	}
	lp, lq := math.Log(p), math.Log1p(-p)
	for k := 0; k <= n; k++ {
		out[k] = math.Exp(lchoose(n, k) + float64(k)*lp + float64(n-k)*lq)
	}
	return out
}

// hyper is the distribution of marked items in a draw of n without replacement from m items of which marked are
// marked: hyper(m, marked, n)[k] is the chance of exactly k.
func hyper(m, marked, n int) []float64 {
	n = min(max(n, 0), m)
	out := make([]float64, n+1)
	total := lchoose(m, n)
	for k := max(0, n-(m-marked)); k <= min(n, marked); k++ {
		out[k] = math.Exp(lchoose(marked, k) + lchoose(m-marked, n-k) - total)
	}
	return out
}

func lchoose(n, k int) float64 {
	if k < 0 || k > n {
		return math.Inf(-1)
	}
	a, _ := math.Lgamma(float64(n + 1))
	b, _ := math.Lgamma(float64(k + 1))
	c, _ := math.Lgamma(float64(n - k + 1))
	return a - b - c
}

// atLeast is the chance a distribution gives k or more.
func atLeast(d []float64, k int) float64 {
	s := 0.0
	for i := max(k, 0); i < len(d); i++ {
		s += d[i]
	}
	return min(s, 1)
}
