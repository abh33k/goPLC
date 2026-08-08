package cell

// Conveyor models the box belt. Boxes are spawned automatically on a timer
// (or via FeedBox) and travel continuously through the robot, scanner and
// sorter zones until they clear the line.
type Conveyor struct {
	boxes      []*Box
	nextID     int
	boxesIn    int
	spawnTimer int
	autoFeed   bool
	cfg        Config
}

type BoxPhase string

const (
	BoxSpawning  BoxPhase = "spawning"
	BoxConveying BoxPhase = "conveying"
	BoxToScanner BoxPhase = "to_scanner"
	BoxToSorter  BoxPhase = "to_sorter"
	BoxSorting   BoxPhase = "sorting"
	BoxDone      BoxPhase = "done"
)

type Box struct {
	ID        int
	Phase     BoxPhase
	HasLabel  bool
	Code      string
	Routed    string // "", "pass", "reject"
	Scanned   bool
	DecodeOK  bool
	Verified  bool
	VerifyOK  bool
	elapsedMs int
}

// ScanEvent is emitted once when a box crosses the scanner.
type ScanEvent struct {
	BoxID  int
	BC2D   string
	ReadOK bool
}

type BoxEvent struct {
	ID     int
	Routed string
}

func (c *Conveyor) reset(cfg Config) {
	c.boxes = nil
	c.nextID = 1
	c.boxesIn = 0
	c.spawnTimer = cfg.BoxSpawnMs
	c.autoFeed = true
	c.cfg = cfg
}

func (c *Conveyor) spawn() {
	c.boxes = append(c.boxes, &Box{ID: c.nextID, Phase: BoxSpawning})
	c.nextID++
	c.boxesIn++
}

// canSpawn enforces a minimum gap so boxes do not overlap on the belt.
func (c *Conveyor) canSpawn() bool {
	for _, b := range c.boxes {
		if b.Phase == BoxSpawning {
			return false
		}
		if b.Phase == BoxConveying && b.elapsedMs < c.cfg.BoxConveyMs/4 {
			return false
		}
	}
	return true
}

func (c *Conveyor) applyBox() *Box {
	for _, b := range c.boxes {
		if b.Phase == BoxConveying && !b.HasLabel && b.elapsedMs >= c.cfg.BoxConveyMs/2 {
			return b
		}
	}
	return nil
}

// inPositionBox is kept as a compatibility alias for cell-level callers;
// the returned box is now moving through the apply zone.
func (c *Conveyor) inPositionBox() *Box {
	return c.applyBox()
}

func (c *Conveyor) atScannerBox() *Box {
	for _, b := range c.boxes {
		if b.Phase == BoxToSorter && !b.Scanned {
			return b
		}
	}
	return nil
}

func (c *Conveyor) boxByID(id int) *Box {
	for _, b := range c.boxes {
		if b.ID == id {
			return b
		}
	}
	return nil
}

// routeAtScanner is retained for direct cell tests and routes the next box
// into the sorting phase.
func (c *Conveyor) routeAtScanner(routed string) {
	b := c.atScannerBox()
	if b == nil || b.Routed != "" {
		return
	}
	b.Routed = routed
	b.Phase = BoxSorting
	b.elapsedMs = 0
}

func (c *Conveyor) advance(dtMs int) []BoxEvent {
	var done []BoxEvent

	if c.autoFeed {
		c.spawnTimer -= dtMs
		if c.spawnTimer <= 0 && c.canSpawn() {
			c.spawn()
			c.spawnTimer = c.cfg.BoxSpawnMs
		}
	}

	for _, b := range c.boxes {
		switch b.Phase {
		case BoxSpawning:
			b.Phase = BoxConveying
		case BoxConveying:
			b.elapsedMs += dtMs
			if b.elapsedMs >= c.cfg.BoxConveyMs {
				b.elapsedMs = 0
				b.Phase = BoxToScanner
			}
		case BoxToScanner:
			b.elapsedMs += dtMs
			if b.elapsedMs >= c.cfg.BoxScannerMs {
				b.elapsedMs = 0
				b.Phase = BoxToSorter
			}
		case BoxToSorter:
			b.elapsedMs += dtMs
			if b.elapsedMs >= c.cfg.BoxSortMs && b.Verified {
				b.elapsedMs = 0
				b.Routed = "pass"
				if !b.VerifyOK {
					b.Routed = "reject"
				}
				b.Phase = BoxSorting
			}
		case BoxSorting:
			b.elapsedMs += dtMs
			if b.elapsedMs >= c.cfg.BoxSortMs {
				b.Phase = BoxDone
				done = append(done, BoxEvent{ID: b.ID, Routed: b.Routed})
			}
		}
	}

	if len(done) > 0 {
		kept := c.boxes[:0]
		for _, b := range c.boxes {
			if b.Phase != BoxDone {
				kept = append(kept, b)
			}
		}
		c.boxes = kept
	}

	return done
}

func (c *Conveyor) position(b *Box) float64 {
	convey := float64(c.cfg.BoxConveyMs)
	scanner := float64(c.cfg.BoxScannerMs)
	sort := float64(c.cfg.BoxSortMs)
	switch b.Phase {
	case BoxSpawning:
		return 0
	case BoxConveying:
		return 0.42 * clamp01(float64(b.elapsedMs)/convey)
	case BoxToScanner:
		return 0.42 + 0.28*clamp01(float64(b.elapsedMs)/scanner)
	case BoxToSorter:
		return 0.70 + 0.18*clamp01(float64(b.elapsedMs)/sort)
	case BoxSorting:
		return 0.88 + 0.12*clamp01(float64(b.elapsedMs)/sort)
	case BoxDone:
		return 1
	default:
		return 0
	}
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}
