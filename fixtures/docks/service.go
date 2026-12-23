// Package docks schedules one warehouse day's loading appointments.
// Each dock has its own calendar of half-open intervals in minutes from midnight.
package docks

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
)

type Slot struct {
	Dock  string `json:"dock"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}
type Booking struct {
	ID int `json:"id"`
	Slot
	Status string `json:"status"`
}

type calendar struct {
	mu      sync.Mutex
	entries []Booking
}

// NewHandler starts an empty day. GET lists all bookings in creation order.
func NewHandler() http.Handler {
	c := &calendar{entries: []Booking{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /bookings", c.create)
	mux.HandleFunc("GET /bookings", c.list)
	return mux
}

func validDock(name string) bool     { return name == "A" || name == "B" }
func validRange(start, end int) bool { return 0 <= start && start < end && end <= 1440 }

func decodeSlot(r *http.Request) (Slot, bool) {
	var input struct {
		Dock  string `json:"dock"`
		Start *int   `json:"start"`
		End   *int   `json:"end"`
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !validDock(input.Dock) ||
		input.Start == nil || input.End == nil || !validRange(*input.Start, *input.End) {
		return Slot{}, false
	}
	return Slot{input.Dock, *input.Start, *input.End}, true
}

// The caller holds mu. Zero excludes no booking.
func (c *calendar) busy(s Slot, except int) bool {
	for _, b := range c.entries {
		if b.ID != except && b.Status == "confirmed" && b.Dock == s.Dock && b.Start < s.End && s.Start < b.End {
			return true
		}
	}
	return false
}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (c *calendar) create(w http.ResponseWriter, r *http.Request) {
	s, ok := decodeSlot(r)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	c.mu.Lock()
	if c.busy(s, 0) {
		c.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		return
	}
	b := Booking{len(c.entries) + 1, s, "confirmed"}
	c.entries = append(c.entries, b)
	c.mu.Unlock()
	respond(w, http.StatusCreated, b)
}

func (c *calendar) list(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	snapshot := append([]Booking{}, c.entries...)
	c.mu.Unlock()
	respond(w, http.StatusOK, snapshot)
}
