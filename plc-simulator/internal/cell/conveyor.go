package cell

// Conveyor models the box belt. Boxes are spawned automatically on a timer
// (or via FeedBox) and travel through phases until they clear the sorter.
// A rising edge on the Release output moves the box waiting at the robot
// position on to the scanner.
type Conveyor struct {
	boxes       []*Box
	nextID      int
	spawnTimer  int
	prevRelease bool
	autoFeed    bool
	cfg         Config
}

type BoxPhase string

const (
	BoxSpawning   BoxPhase = "spawning"
	BoxConveying  BoxPhase = "conveying"
	BoxInPosition BoxPhase = "in_position"
	BoxToScanner  BoxPhase = "to_scanner"
	BoxSorting    BoxPhase = "sorting"
	BoxDone       BoxPhase = "done"
)

type Box struct {
	ID        int
	Phase     BoxPhase
	HasLabel  bool
	Code      string
	Routed    string // "", "pass", "reject"
	Scanned   bool
	DecodeOK  bool
	elapsedMs int
	atScanner bool
}

type BoxEvent struct {
	ID     int
	Routed string
}

func (c *Conveyor) reset(cfg Config) {
	c.boxes = nil
	c.nextID = 1
	c.spawnTimer = cfg.BoxSpawnMs
	c.prevRelease = false
	c.autoFeed = true
	c.cfg = cfg
}

func (c *Conveyor) spawn() {
	c.boxes = append(c.boxes, &Box{ID: c.nextID, Phase: BoxSpawning})
	c.nextID++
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

func (c *Conveyor) inPositionBox() *Box {
	for _, b := range c.boxes {
		if b.Phase == BoxInPosition {
			return b
		}
	}
	return nil
}

func (c *Conveyor) atScannerBox() *Box {
	for _, b := range c.boxes {
		if b.Phase == BoxToScanner && b.atScanner {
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

// routeAtScanner sends the box currently at the scanner down the pass or
// reject chute.
func (c *Conveyor) routeAtScanner(routed string) {
	b := c.atScannerBox()
	if b == nil || b.Routed != "" {
		return
	}
	b.Routed = routed
	b.Phase = BoxSorting
	b.elapsedMs = 0
	b.atScanner = false
}

func (c *Conveyor) advance(dtMs int, release bool) []BoxEvent {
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
				b.Phase = BoxInPosition
			}
		case BoxToScanner:
			if !b.atScanner {
				b.elapsedMs += dtMs
				if b.elapsedMs >= c.cfg.BoxScannerMs {
					b.elapsedMs = 0
					b.atScanner = true
				}
			}
		case BoxSorting:
			b.elapsedMs += dtMs
			if b.elapsedMs >= c.cfg.BoxSortMs {
				b.Phase = BoxDone
				done = append(done, BoxEvent{ID: b.ID, Routed: b.Routed})
			}
		}
	}

	if release && !c.prevRelease {
		if b := c.inPositionBox(); b != nil {
			b.Phase = BoxToScanner
			b.elapsedMs = 0
			b.atScanner = false
		}
	}
	c.prevRelease = release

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
