// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// The process-wide view of Dunvex Core: the last log lines of every engine
// and the engine instances running now, for the panel's Cores page.

const logMax = 300

var logs struct {
	mu    sync.Mutex
	lines []string
}

// Output, when set, also receives every line Logf records (the process log).
var Output func(line string)

// Logf records one line, stamped with the time, in the shared ring.
func Logf(format string, args ...any) {
	line := time.Now().Format("2006-01-02 15:04:05 ") + fmt.Sprintf(format, args...)
	logs.mu.Lock()
	logs.lines = append(logs.lines, line)
	if len(logs.lines) > logMax {
		logs.lines = append([]string(nil), logs.lines[len(logs.lines)-logMax:]...)
	}
	logs.mu.Unlock()
	if Output != nil {
		Output(line)
	}
}

// Logs returns the last lines Logf recorded, oldest first.
func Logs() []string {
	logs.mu.Lock()
	defer logs.mu.Unlock()
	return append([]string{}, logs.lines...)
}

// Instance is one running engine: a Nox listener, a Velox dialer, Lynx.
type Instance struct {
	ID     int64  `json:"id"`
	Engine string `json:"engine"` // "nox", "velox", "lynx"
	Role   string `json:"role"`   // "listen", "dial", "brain"
	Label  string `json:"label,omitempty"`
	Since  int64  `json:"since"` // unix seconds
	State  string `json:"state,omitempty"`
}

var live struct {
	mu    sync.Mutex
	next  int64
	items map[int64]*liveItem
}

type liveItem struct {
	inst  Instance
	state func() string
}

// Register records a running engine instance; state (optional) is asked for a
// one-word state whenever Running is called. The returned func removes it.
func Register(engine, role, label string, state func() string) (unregister func()) {
	live.mu.Lock()
	if live.items == nil {
		live.items = map[int64]*liveItem{}
	}
	live.next++
	id := live.next
	live.items[id] = &liveItem{inst: Instance{ID: id, Engine: engine, Role: role, Label: label, Since: time.Now().Unix()}, state: state}
	live.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			live.mu.Lock()
			delete(live.items, id)
			live.mu.Unlock()
		})
	}
}

// Running lists the engine instances running in this process, oldest first.
func Running() []Instance {
	live.mu.Lock()
	items := make([]*liveItem, 0, len(live.items))
	for _, it := range live.items {
		items = append(items, it)
	}
	live.mu.Unlock()
	out := make([]Instance, 0, len(items))
	for _, it := range items {
		in := it.inst
		if it.state != nil {
			in.State = it.state()
		}
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
