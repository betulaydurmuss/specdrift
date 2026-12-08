package server

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/betulaydurmuss/specdrift/internal/spec"
)

// Edition is one version of the description, in the order given.
type Edition struct {
	Path   string
	Spec   *spec.Spec
	Loaded time.Time
	// Err is set when the file could not be read; Spec then holds the last
	// version that could.
	Err string
	mod time.Time
}

// Editions holds the descriptions being compared and reloads them when
// their files change.
type Editions struct {
	mu   sync.RWMutex
	list []*Edition
	subs map[chan int]struct{}
	// OnChange is called with the newest description after any reload.
	OnChange func(*spec.Spec)
}

// Fixed wraps descriptions that are not files, such as the demo.
func Fixed(specs []*spec.Spec) *Editions {
	e := &Editions{subs: map[chan int]struct{}{}}
	for _, s := range specs {
		e.list = append(e.list, &Edition{Spec: s, Loaded: time.Now()})
	}
	return e
}

// Open loads every file; any failure is returned, since there is no older
// version to fall back on yet.
func Open(paths []string) (*Editions, error) {
	e := &Editions{subs: map[chan int]struct{}{}}
	for _, p := range paths {
		s, err := spec.Load(p)
		if err != nil {
			return nil, err
		}
		ed := &Edition{Path: p, Spec: s, Loaded: time.Now()}
		if st, err := os.Stat(p); err == nil {
			ed.mod = st.ModTime()
		}
		e.list = append(e.list, ed)
	}
	return e, nil
}

// List returns a copy of the editions.
func (e *Editions) List() []Edition {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]Edition, len(e.list))
	for i, ed := range e.list {
		out[i] = *ed
	}
	return out
}

// Get returns edition i, counting from 0; negative counts from the end.
func (e *Editions) Get(i int) (*spec.Spec, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if i < 0 {
		i += len(e.list)
	}
	if i < 0 || i >= len(e.list) {
		return nil, false
	}
	return e.list[i].Spec, true
}

// Len is the number of editions.
func (e *Editions) Len() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.list)
}

// Watch reloads changed files every interval until ctx ends.
func (e *Editions) Watch(ctx context.Context, every time.Duration, onErr func(path string, err error)) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.reload(onErr)
		}
	}
}

func (e *Editions) reload(onErr func(string, error)) {
	e.mu.RLock()
	list := append([]*Edition(nil), e.list...)
	e.mu.RUnlock()
	changed := -1
	for i, ed := range list {
		if ed.Path == "" {
			continue
		}
		st, err := os.Stat(ed.Path)
		if err != nil || st.ModTime().Equal(ed.mod) {
			continue
		}
		s, err := spec.Load(ed.Path)
		e.mu.Lock()
		ed.mod = st.ModTime()
		if err != nil {
			ed.Err = err.Error()
			if onErr != nil {
				onErr(ed.Path, err)
			}
		} else {
			ed.Spec, ed.Err, ed.Loaded = s, "", time.Now()
		}
		e.mu.Unlock()
		changed = i
	}
	if changed < 0 {
		return
	}
	last, _ := e.Get(-1)
	if e.OnChange != nil {
		e.OnChange(last)
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	for ch := range e.subs {
		select {
		case ch <- changed:
		default:
		}
	}
}

// Subscribe reports the index of each edition that was reloaded.
func (e *Editions) Subscribe() (<-chan int, func()) {
	ch := make(chan int, 8)
	e.mu.Lock()
	e.subs[ch] = struct{}{}
	e.mu.Unlock()
	return ch, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if _, ok := e.subs[ch]; ok {
			delete(e.subs, ch)
			close(ch)
		}
	}
}
