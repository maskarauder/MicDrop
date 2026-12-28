// SPDX-License-Identifier: MPL-2.0

package main

import (
	"sync"

	"github.com/maskarauder/MicDrop/internal/desktop"
)

// deviceCommandDispatcher executes per-phone host commands (device_audio and
// phone_settings) concurrently across phones while preserving FIFO order within
// each phone. A phone blocked inside Offer or Status cannot delay commands,
// pairing, revocation, or watchdog handling for any other phone.
//
// Each phone has at most one active worker goroutine, which exits as soon as
// its queue drains. Unstarted device_audio commands for the same phone coalesce
// to the latest request so rapid toggles stay bounded and carry the newest
// RequestID.
type deviceCommandDispatcher struct {
	mu      sync.Mutex
	closed  bool
	queues  map[string]*deviceCommandQueue
	wg      sync.WaitGroup
	execute func(desktop.Command)
}

type deviceCommandQueue struct {
	items []desktop.Command
}

// Preserve both clicks if they changed different controls and neither
// has run yet. Never import the untouched value from a pending UI row.
func coalesceAudio(previous, next desktop.Command) desktop.Command {
	if previous.Audio == nil || next.Audio == nil || previous.AudioOnly == next.AudioOnly {
		return next
	}
	audio := *next.Audio
	switch next.AudioOnly {
	case desktop.MuteOnly:
		audio.Deafened = previous.Audio.Deafened
	case desktop.DeafenOnly:
		audio.Muted = previous.Audio.Muted
	default:
		return next
	}
	next.Audio = &audio
	next.AudioOnly = desktop.BothControls
	return next
}

func newDeviceCommandDispatcher(execute func(desktop.Command)) *deviceCommandDispatcher {
	return &deviceCommandDispatcher{
		queues:  make(map[string]*deviceCommandQueue),
		execute: execute,
	}
}

func (d *deviceCommandDispatcher) Submit(cmd desktop.Command) bool {
	if d == nil || cmd.Value == "" {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return false
	}
	if q, ok := d.queues[cmd.Value]; ok {
		if cmd.Action == "device_audio" && len(q.items) > 0 && q.items[len(q.items)-1].Action == "device_audio" {
			last := len(q.items) - 1
			q.items[last] = coalesceAudio(q.items[last], cmd)
		} else {
			q.items = append(q.items, cmd)
		}
		return true
	}
	q := &deviceCommandQueue{items: []desktop.Command{cmd}}
	d.queues[cmd.Value] = q
	d.wg.Add(1)
	go d.run(cmd.Value, q)
	return true
}

func (d *deviceCommandDispatcher) run(key string, q *deviceCommandQueue) {
	defer d.wg.Done()
	for {
		d.mu.Lock()
		if d.closed || len(q.items) == 0 || d.queues[key] != q {
			if d.queues[key] == q {
				delete(d.queues, key)
			}
			d.mu.Unlock()
			return
		}
		cmd := q.items[0]
		q.items = q.items[1:]
		if len(q.items) == 0 {
			q.items = nil
		}
		d.mu.Unlock()
		d.execute(cmd)
	}
}

// Cancel drops unstarted queued commands for key (for example when a phone is
// revoked). Any command already executing finishes on its own, and a later
// re-pair starts a fresh queue without observing dropped work.
func (d *deviceCommandDispatcher) Cancel(key string) {
	if d == nil || key == "" {
		return
	}
	d.mu.Lock()
	if q, ok := d.queues[key]; ok {
		q.items = nil
		delete(d.queues, key)
	}
	d.mu.Unlock()
}

// StopAccepting stops new submissions and drops all unstarted queued commands
// without blocking on in-flight workers. Pair with Wait after Host.Close.
func (d *deviceCommandDispatcher) StopAccepting() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.closed = true
	for key, q := range d.queues {
		q.items = nil
		delete(d.queues, key)
	}
	d.mu.Unlock()
}

// Wait blocks until all in-flight per-device workers have exited.
func (d *deviceCommandDispatcher) Wait() {
	if d == nil {
		return
	}
	d.wg.Wait()
}

// Close stops accepting work, discards queued items, and waits for active workers.
func (d *deviceCommandDispatcher) Close() {
	d.StopAccepting()
	d.Wait()
}
