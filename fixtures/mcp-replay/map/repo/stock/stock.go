// Package stock counts the parts on the depot's shelves.
package stock

// Shelf holds a count per part.
type Shelf struct {
	counts map[string]int
}

// Reserve takes parts off the shelf, or refuses when too few are left.
func (s *Shelf) Reserve(part string, quantity int) bool {
	if s.counts[part] < quantity {
		return false
	}
	s.counts[part] -= quantity
	return true
}

// Release puts parts back.
func (s *Shelf) Release(part string, quantity int) {
	if s.counts == nil {
		s.counts = map[string]int{}
	}
	s.counts[part] += quantity
}

// Cancel drops every count, for a shelf taken out of use.
func (s *Shelf) Cancel() {
	s.counts = nil
}
