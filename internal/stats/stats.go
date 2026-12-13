// Package stats counts requests per proxy and per key, and keeps the latest
// failures, so the panel can show usage and help find problems.
//
// It never records a path, a query, a body or a client address: a Telegram
// path holds the bot token, and an address says who the user is.
package stats

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/mtnaskari/gozar/internal/vault"
)

// File is the name of the sealed stats inside the data directory.
const File = "stats.gzr"

// Purpose is the vault purpose for the stats file.
const Purpose = "stats"

// Hours of history kept per proxy.
const Hours = 7 * 24

// MaxFailures is how many failures are kept.
const MaxFailures = 500

// Outcome classifies a finished request.
type Outcome int

// Outcomes.
const (
	OK          Outcome = iota // 1xx to 3xx
	ClientError                // 4xx from the upstream: a wrong token or bad request, not gozar's fault
	Failure                    // 5xx, or the upstream could not be reached
)

// Classify returns the outcome of a status code. A status of 0 means the
// upstream was not reached.
func Classify(status int) Outcome {
	switch {
	case status == 0 || status >= 500:
		return Failure
	case status >= 400:
		return ClientError
	default:
		return OK
	}
}

// Event is one finished request.
type Event struct {
	Time    time.Time
	ProxyID string
	KeyID   string
	Status  int    // 0 when the upstream was not reached
	Reason  string // for failures: a short, path-free description
	Ms      int64
}

// Bucket counts the requests of one hour.
type Bucket struct {
	Hour        int64 `json:"hour"` // Unix time / 3600
	OK          int64 `json:"ok"`
	ClientError int64 `json:"client_error"`
	Failure     int64 `json:"failure"`
	MsSum       int64 `json:"ms_sum"`
}

// Total is the number of requests in the bucket.
func (b Bucket) Total() int64 { return b.OK + b.ClientError + b.Failure }

// ProxyStats are the counters of one proxy.
type ProxyStats struct {
	OK          int64     `json:"ok"`
	ClientError int64     `json:"client_error"`
	Failure     int64     `json:"failure"`
	Last        time.Time `json:"last"`
	History     []Bucket  `json:"history"` // oldest first, only hours with requests
}

// KeyStats are the counters of one key.
type KeyStats struct {
	Count int64     `json:"count"`
	Last  time.Time `json:"last"`
}

// FailureEntry is one failed request.
type FailureEntry struct {
	Time    time.Time `json:"time"`
	ProxyID string    `json:"proxy_id"`
	KeyID   string    `json:"key_id"`
	Status  int       `json:"status"`
	Reason  string    `json:"reason"`
	Ms      int64     `json:"ms"`
}

type data struct {
	Proxies  map[string]*ProxyStats `json:"proxies"`
	Keys     map[string]*KeyStats   `json:"keys"`
	Failures []FailureEntry         `json:"failures"`
}

// Recorder holds the counters in memory. Save writes them, sealed.
type Recorder struct {
	mu    sync.Mutex
	d     data
	v     *vault.Vault
	path  string
	dirty bool
}

// Open loads the stats from dir, or starts empty. A file that can't be read
// is set aside rather than blocking the start: losing counters is acceptable.
func Open(dir string, v *vault.Vault) (*Recorder, error) {
	r := &Recorder{v: v, path: filepath.Join(dir, File)}
	r.d = data{Proxies: map[string]*ProxyStats{}, Keys: map[string]*KeyStats{}}
	raw, err := v.ReadFile(r.path, Purpose)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return r, nil
	case err != nil:
		return r, err
	}
	var d data
	if err := json.Unmarshal(raw, &d); err != nil {
		return r, err
	}
	if d.Proxies != nil {
		r.d.Proxies = d.Proxies
	}
	if d.Keys != nil {
		r.d.Keys = d.Keys
	}
	r.d.Failures = d.Failures
	return r, nil
}

// Record counts one request.
func (r *Recorder) Record(e Event) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	e.Time = e.Time.UTC()
	out := Classify(e.Status)
	hour := e.Time.Unix() / 3600

	r.mu.Lock()
	defer r.mu.Unlock()
	r.dirty = true
	p := r.d.Proxies[e.ProxyID]
	if p == nil {
		p = &ProxyStats{}
		r.d.Proxies[e.ProxyID] = p
	}
	p.Last = e.Time
	n := len(p.History)
	if n == 0 || p.History[n-1].Hour < hour {
		p.History = append(p.History, Bucket{Hour: hour})
		n++
		if cut := sort.Search(n, func(i int) bool { return p.History[i].Hour > hour-Hours }); cut > 0 {
			p.History = append([]Bucket(nil), p.History[cut:]...)
			n = len(p.History)
		}
	}
	b := &p.History[n-1]
	if b.Hour != hour { // an event from an earlier hour, after a clock change: count it in the newest
		hour = b.Hour
	}
	b.MsSum += e.Ms
	switch out {
	case OK:
		p.OK++
		b.OK++
	case ClientError:
		p.ClientError++
		b.ClientError++
	case Failure:
		p.Failure++
		b.Failure++
		r.d.Failures = append(r.d.Failures, FailureEntry(e))
		if over := len(r.d.Failures) - MaxFailures; over > 0 {
			r.d.Failures = append([]FailureEntry(nil), r.d.Failures[over:]...)
		}
	}
	if e.KeyID != "" {
		k := r.d.Keys[e.KeyID]
		if k == nil {
			k = &KeyStats{}
			r.d.Keys[e.KeyID] = k
		}
		k.Count++
		k.Last = e.Time
	}
}

// Proxy returns a copy of a proxy's counters, with history trimmed to the window.
func (r *Recorder) Proxy(id string, now time.Time) ProxyStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.d.Proxies[id]
	if p == nil {
		return ProxyStats{}
	}
	out := *p
	from := now.UTC().Unix()/3600 - Hours
	out.History = nil
	for _, b := range p.History {
		if b.Hour > from {
			out.History = append(out.History, b)
		}
	}
	return out
}

// Key returns a key's counters.
func (r *Recorder) Key(id string) KeyStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	if k := r.d.Keys[id]; k != nil {
		return *k
	}
	return KeyStats{}
}

// Failures returns the newest failures first, only for proxies allowed reports true.
func (r *Recorder) Failures(allowed func(proxyID string) bool, limit int) []FailureEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []FailureEntry
	for i := len(r.d.Failures) - 1; i >= 0 && len(out) < limit; i-- {
		if f := r.d.Failures[i]; allowed(f.ProxyID) {
			out = append(out, f)
		}
	}
	return out
}

// Forget drops the counters of proxies and keys that no longer exist.
func (r *Recorder) Forget(proxyExists, keyExists func(id string) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id := range r.d.Proxies {
		if !proxyExists(id) {
			delete(r.d.Proxies, id)
			r.dirty = true
		}
	}
	for id := range r.d.Keys {
		if !keyExists(id) {
			delete(r.d.Keys, id)
			r.dirty = true
		}
	}
	kept := r.d.Failures[:0:0]
	for _, f := range r.d.Failures {
		if proxyExists(f.ProxyID) {
			kept = append(kept, f)
		}
	}
	if len(kept) != len(r.d.Failures) {
		r.d.Failures, r.dirty = kept, true
	}
}

// Save writes the counters if they changed since the last save.
func (r *Recorder) Save() error {
	r.mu.Lock()
	if !r.dirty {
		r.mu.Unlock()
		return nil
	}
	raw, err := json.Marshal(r.d)
	r.dirty = false
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if err := r.v.WriteFile(r.path, Purpose, raw); err != nil {
		r.mu.Lock()
		r.dirty = true
		r.mu.Unlock()
		return err
	}
	return nil
}
