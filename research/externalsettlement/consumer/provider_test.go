package consumer

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// booking is what the provider holds under a key. It is the oracle: the tests
// count bookings here and never infer them from the store.
type booking struct {
	Key    string `json:"key"`
	Event  string `json:"event"`
	Person string `json:"person"`
	ID     string `json:"id"`
	Seat   string `json:"seat"`
}

// provider is a seat-booking service outside ALAN. It does not deduplicate:
// every request that arrives and is not voided books a seat.
type provider struct {
	*httptest.Server
	mu       sync.Mutex
	bookings []booking
	voided   map[string]bool
	emails   []string
	contacts int // every HTTP request of any kind
	posts    int // POST /book only

	loseReply bool          // apply, then cut the connection
	loseFirst bool          // cut the connection, keep the request in flight in held
	held      []booking     // requests that have not arrived yet
	readDown  int           // this many lookups answer 503
	blind     int           // this many lookups miss an existing booking (stale replica)
	replyWait time.Duration // apply at once, answer after this
}

func newProvider(t testing.TB) *provider {
	p := &provider{voided: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /book", p.book)
	mux.HandleFunc("GET /booking", p.lookup)
	mux.HandleFunc("POST /void", p.void)
	mux.HandleFunc("POST /email", p.email)
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

func cut(w http.ResponseWriter) {
	c, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		c.Close()
	}
}

// arrive applies one request, unless its key was voided. Callers hold p.mu.
func (p *provider) arrive(b booking) (booking, bool) {
	if p.voided[b.Key] {
		return b, false
	}
	n := len(p.bookings) + 1
	b.ID, b.Seat = fmt.Sprintf("bk-%d", n), fmt.Sprintf("A%d", n)
	p.bookings = append(p.bookings, b)
	return b, true
}

func (p *provider) deliverHeld() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, b := range p.held {
		p.arrive(b)
	}
	p.held = nil
}

func (p *provider) book(w http.ResponseWriter, r *http.Request) {
	var b booking
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &b)
	b.Key = r.Header.Get("X-Request-Key")
	p.mu.Lock()
	p.contacts++
	p.posts++
	if p.loseFirst {
		p.loseFirst = false
		p.held = append(p.held, b)
		p.mu.Unlock()
		cut(w)
		return
	}
	b, ok := p.arrive(b)
	lose, wait := p.loseReply, p.replyWait
	p.mu.Unlock()
	time.Sleep(wait)
	switch {
	case lose:
		cut(w)
	case !ok:
		http.Error(w, "voided", http.StatusGone)
	default:
		_ = json.NewEncoder(w).Encode(b)
	}
}

func (p *provider) find(key string) (booking, bool) {
	for _, b := range p.bookings {
		if b.Key == key {
			return b, true
		}
	}
	return booking{}, false
}

// lookup answers from the ledger. 404 means "nothing under this key now".
func (p *provider) lookup(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.contacts++
	if p.readDown > 0 {
		p.readDown--
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	b, ok := p.find(r.URL.Query().Get("key"))
	if ok && p.blind > 0 {
		p.blind--
		ok = false
	}
	if !ok {
		http.Error(w, "none", http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(b)
}

// void is the provider's fence: it returns the booking under the key, or, if
// there is none, refuses every later request with that key.
func (p *provider) void(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.contacts++
	key := r.URL.Query().Get("key")
	if b, ok := p.find(key); ok {
		_ = json.NewEncoder(w).Encode(b)
		return
	}
	p.voided[key] = true
	http.Error(w, "voided", http.StatusGone)
}

func (p *provider) email(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.contacts++
	p.emails = append(p.emails, string(raw))
	fmt.Fprintf(w, "msg-%d", len(p.emails))
}

func (p *provider) count() (bookings, posts, emails, contacts int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.bookings), p.posts, len(p.emails), p.contacts
}
