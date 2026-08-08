package cell

import "math/rand"

// Scanner reads the code on a box at the scanner station. A blank code
// (paste failure) is always undecodable; otherwise decoding succeeds unless
// the configured fail rate is hit.
type Scanner struct {
	failRate float64
}

func (s *Scanner) reset(cfg Config) {
	s.failRate = cfg.ScanFailRate
}

func (s *Scanner) decode(code string, rng *rand.Rand, overrides FaultOverrides) bool {
	if overrides.ScannerFault {
		return false
	}
	if overrides.ScannerNoRead {
		return false
	}
	if code == "" {
		return false
	}
	return rng.Float64() >= s.failRate
}
