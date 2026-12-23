package docks_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/cristiangirlea/hrn-evals/fixtures/docks"
)

const first = `{"dock":"A","start":60,"end":120}`

func call(t *testing.T, h http.Handler, method, path, body string, status int) string {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: got %d, want %d", method, path, w.Code, status)
	}
	if (status == 200 || status == 201) && !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatal("expected JSON")
	}
	return w.Body.String()
}

// Exercise the same operation on a shared calendar from concurrent clients.
func competing(t *testing.T, h http.Handler, method, path, body string, want int) {
	t.Helper()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
			if w.Code != want {
				t.Errorf("%s %s: got %d, want %d", method, path, w.Code, want)
			}
		})
	}
	wg.Wait()
}

// A query racing with the first booking may see either complete snapshot.
func duringBooking(t *testing.T, path string, valid func(string) bool) {
	t.Helper()
	h := docks.NewHandler()
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			<-start
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if w.Code != 200 || !valid(w.Body.String()) {
				t.Errorf("inconsistent %s: %d %s", path, w.Code, w.Body)
			}
		})
	}
	close(start)
	defer wg.Wait()
	call(t, h, "POST", "/bookings", `{"dock":"A","start":0,"end":60}`, 201)
}

func TestBookingCalendar(t *testing.T) {
	h := docks.NewHandler()
	if got := call(t, h, "GET", "/bookings", "", 200); strings.TrimSpace(got) != "[]" {
		t.Fatal(got)
	}
	for _, bad := range []string{"{", first + first, `{"dock":"A","end":120}`, `{"dock":"A","start":0,"end":1441}`, `{"dock":"C","start":0,"end":60}`, `{"dock":"B","start":90,"end":90}`} {
		call(t, h, "POST", "/bookings", bad, 400)
	}
	call(t, h, "POST", "/bookings", first, 201)
	call(t, h, "POST", "/bookings", first, 409)
	call(t, h, "POST", "/bookings", `{"dock":"B","start":60,"end":120}`, 201)
	call(t, h, "POST", "/bookings", `{"dock":"A","start":120,"end":1440}`, 201)
	var got []docks.Booking
	data := call(t, h, "GET", "/bookings", "", 200)
	if json.Unmarshal([]byte(data), &got) != nil || len(got) != 3 || got[0].Dock != "A" || got[1].Dock != "B" || got[2].Start != 120 {
		t.Fatal(data)
	}
	for i, b := range got {
		if b.ID != i+1 || b.Status != "confirmed" {
			t.Fatal(data)
		}
	}
}

func TestCompetingBookings(t *testing.T) {
	h := docks.NewHandler()
	var wg sync.WaitGroup
	codes := make(chan int, 12)
	for range cap(codes) {
		wg.Go(func() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/bookings", strings.NewReader(first)))
			codes <- w.Code
		})
	}
	wg.Wait()
	close(codes)
	created := 0
	for code := range codes {
		switch code {
		case 201:
			created++
		case 409:
		default:
			t.Fatalf("unexpected status %d", code)
		}
	}
	if created != 1 {
		t.Fatalf("%d bookings accepted for one slot", created)
	}
}
