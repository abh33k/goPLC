package cell

// Config holds timings and failure rates for the deterministic cell model.
// Defaults mirror animation/factory-sorting-sim.html; durations are in
// milliseconds and are divided by SpeedMultiplier before being applied.
type Config struct {
	LabelType       string // "large" (WS51) or "small" (WS52)
	SpeedMultiplier float64
	PrintLargeMs    int
	PrintSmallMs    int
	RobotReachMs    int
	RobotPickMs     int
	RobotWaitMs     int
	RobotTrackMs    int
	RobotApplyMs    int
	RobotReturnMs   int
	BoxSpawnMs      int
	BoxConveyMs     int
	BoxScannerMs    int
	BoxSortMs       int
	PickFailRate    float64
	PasteFailRate   float64
	ScanFailRate    float64
	PulseMs         int
}

// DefaultConfig returns timings matching the reference animation.
func DefaultConfig() Config {
	return Config{
		LabelType:       "large",
		SpeedMultiplier: 1,
		PrintLargeMs:    1500,
		PrintSmallMs:    900,
		RobotReachMs:    300,
		RobotPickMs:     400,
		RobotWaitMs:     200,
		RobotTrackMs:    300,
		RobotApplyMs:    600,
		RobotReturnMs:   400,
		BoxSpawnMs:      2500,
		BoxConveyMs:     2500,
		BoxScannerMs:    2000,
		BoxSortMs:       1500,
		PickFailRate:    0,
		PasteFailRate:   0,
		ScanFailRate:    0,
		PulseMs:         5,
	}
}

// withDefaults fills zero-valued fields with their defaults.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.LabelType == "" {
		c.LabelType = d.LabelType
	}
	if c.SpeedMultiplier <= 0 {
		c.SpeedMultiplier = d.SpeedMultiplier
	}
	if c.PrintLargeMs == 0 {
		c.PrintLargeMs = d.PrintLargeMs
	}
	if c.PrintSmallMs == 0 {
		c.PrintSmallMs = d.PrintSmallMs
	}
	if c.RobotReachMs == 0 {
		c.RobotReachMs = d.RobotReachMs
	}
	if c.RobotPickMs == 0 {
		c.RobotPickMs = d.RobotPickMs
	}
	if c.RobotWaitMs == 0 {
		c.RobotWaitMs = d.RobotWaitMs
	}
	if c.RobotTrackMs == 0 {
		c.RobotTrackMs = d.RobotTrackMs
	}
	if c.RobotApplyMs == 0 {
		c.RobotApplyMs = d.RobotApplyMs
	}
	if c.RobotReturnMs == 0 {
		c.RobotReturnMs = d.RobotReturnMs
	}
	if c.BoxSpawnMs == 0 {
		c.BoxSpawnMs = d.BoxSpawnMs
	}
	if c.BoxConveyMs == 0 {
		c.BoxConveyMs = d.BoxConveyMs
	}
	if c.BoxScannerMs == 0 {
		c.BoxScannerMs = d.BoxScannerMs
	}
	if c.BoxSortMs == 0 {
		c.BoxSortMs = d.BoxSortMs
	}
	if c.PulseMs == 0 {
		c.PulseMs = d.PulseMs
	}
	return c
}

// FastConfig returns timings scaled down for tests, with every failure rate
// at zero so device runs are deterministic. It is not used in production.
func FastConfig() Config {
	cfg := DefaultConfig()
	cfg.PrintLargeMs = 100
	cfg.RobotReachMs = 10
	cfg.RobotPickMs = 10
	cfg.RobotWaitMs = 10
	cfg.RobotTrackMs = 10
	cfg.RobotApplyMs = 10
	cfg.RobotReturnMs = 10
	cfg.BoxSpawnMs = 10000
	cfg.BoxConveyMs = 100
	cfg.BoxScannerMs = 100
	cfg.BoxSortMs = 100
	cfg.PickFailRate = 0
	cfg.PasteFailRate = 0
	cfg.ScanFailRate = 0
	cfg.PulseMs = 5
	return cfg
}
