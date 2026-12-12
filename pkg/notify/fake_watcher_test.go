/**
 * Gaze (https://github.com/wtetsu/gaze/)
 * Copyright 2020-present wtetsu
 * Licensed under MIT
 */

package notify

import (
	"sync"

	"github.com/fsnotify/fsnotify"
)

// fakeWatcher models how fsnotify v1.10.1 behaves on Windows, so that its blocking rules can be tested
// on every OS and in a fixed order:
//   - One goroutine (loop) handles Add requests and sends events and errors, one thing at a time.
//   - While that goroutine waits to send an event or an error (Events is full, or nobody reads Errors),
//     it does not take Add requests, so Add does not return until someone reads.
//   - Close hands a token to that goroutine and waits for it to tear down. With closeGate set,
//     Close blocks until the gate opens, as when fsnotify loses the token (sendError, see design F4).
type fakeWatcher struct {
	events chan fsnotify.Event
	errors chan error
	input  chan fakeAdd
	emits  chan []fakeItem
	done   chan chan struct{} // buffered, like fsnotify's
	exited chan struct{}      // closed when loop has torn down

	// Set before the watcher is used.
	addGates  map[string]chan struct{} // Add(name) waits for the gate before it reaches loop
	addErrors map[string]error         // Add(name) returns this error
	closeGate chan struct{}            // Close waits for it before it starts

	mu      sync.Mutex
	added   []string
	active  int  // Add/Close calls in progress
	overlap bool // two calls were ever in progress at once
	entered chan string
}

type fakeAdd struct {
	name  string
	reply chan error
}

type fakeItem struct {
	event *fsnotify.Event
	err   error
}

func newFakeWatcher(eventBuffer int) *fakeWatcher {
	f := &fakeWatcher{
		events:    make(chan fsnotify.Event, eventBuffer),
		errors:    make(chan error),
		input:     make(chan fakeAdd),
		emits:     make(chan []fakeItem, 100),
		done:      make(chan chan struct{}, 1),
		exited:    make(chan struct{}),
		addGates:  map[string]chan struct{}{},
		addErrors: map[string]error{},
		entered:   make(chan string, 100),
	}
	go f.loop()
	return f
}

func (f *fakeWatcher) Events() <-chan fsnotify.Event { return f.events }
func (f *fakeWatcher) Errors() <-chan error          { return f.errors }

func (f *fakeWatcher) Add(name string) error {
	f.enter("Add " + name)
	defer f.leave()
	if gate := f.addGates[name]; gate != nil {
		<-gate
	}
	reply := make(chan error, 1)
	select {
	case f.input <- fakeAdd{name, reply}: // waits while loop is busy sending
		return <-reply
	case <-f.exited:
		return fsnotify.ErrClosed
	}
}

func (f *fakeWatcher) Close() error {
	f.enter("Close")
	defer f.leave()
	if f.closeGate != nil {
		<-f.closeGate
	}
	select {
	case <-f.exited:
		return nil // already closed
	default:
	}
	ch := make(chan struct{})
	f.done <- ch
	<-ch
	return nil
}

// emit makes the watcher deliver these events, in order. They all reach loop at once.
func (f *fakeWatcher) emit(events ...fsnotify.Event) {
	items := make([]fakeItem, len(events))
	for i := range events {
		items[i] = fakeItem{event: &events[i]}
	}
	f.emits <- items
}

// emitError makes the watcher deliver an error.
func (f *fakeWatcher) emitError(err error) {
	f.emits <- []fakeItem{{err: err}}
}

func (f *fakeWatcher) loop() {
	var pending []fakeItem
	for {
		// Take everything emitted so far before anything else, so that tests control the order.
		for more := true; more; {
			select {
			case items := <-f.emits:
				pending = append(pending, items...)
			default:
				more = false
			}
		}

		if len(pending) > 0 {
			var events chan fsnotify.Event
			var errs chan error
			head := pending[0]
			var ev fsnotify.Event
			if head.event != nil {
				events, ev = f.events, *head.event
			} else {
				errs = f.errors
			}
			select {
			case events <- ev:
				pending = pending[1:]
			case errs <- head.err:
				pending = pending[1:]
			case ch := <-f.done:
				f.teardown(ch)
				return
			}
			continue
		}

		select {
		case req := <-f.input:
			f.mu.Lock()
			err := f.addErrors[req.name]
			if err == nil {
				f.added = append(f.added, req.name)
			}
			f.mu.Unlock()
			req.reply <- err
		case items := <-f.emits:
			pending = append(pending, items...)
		case ch := <-f.done:
			f.teardown(ch)
			return
		}
	}
}

func (f *fakeWatcher) teardown(ch chan struct{}) {
	close(f.events)
	close(f.errors)
	close(f.exited)
	close(ch)
}

func (f *fakeWatcher) enter(call string) {
	f.mu.Lock()
	f.active++
	if f.active > 1 {
		f.overlap = true
	}
	f.mu.Unlock()
	select {
	case f.entered <- call:
	default: // nobody is watching the calls
	}
}

func (f *fakeWatcher) leave() {
	f.mu.Lock()
	f.active--
	f.mu.Unlock()
}

func (f *fakeWatcher) addedDirs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.added...)
}

func (f *fakeWatcher) overlapped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.overlap
}
