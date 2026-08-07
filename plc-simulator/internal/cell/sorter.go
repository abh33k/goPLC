package cell

// Sorter watches the reject/pass gate outputs and routes the box at the
// scanner accordingly. Routing itself is handled by the Cell.
type Sorter struct {
	prevReject bool
	prevPass   bool
}

func (s *Sorter) reset(cfg Config) {
	s.prevReject = false
	s.prevPass = false
}
