//go:build !linux

package clockkeeper

import "time"

// systemKernel cannot read or set the clock here: the keeper reports the
// clock's source as unknown and leaves it alone.
type systemKernel struct{}

func (systemKernel) Status() (KernelStatus, error) { return KernelStatus{}, ErrUnsupported }
func (systemKernel) Slew(time.Duration) error      { return ErrUnsupported }
func (systemKernel) Step(time.Duration) error      { return ErrUnsupported }

func systemUptime() time.Duration { return 0 }

// soloLock: one process alone keeps the clock.
type soloLock struct{}

func newHostLock() hostLock { return soloLock{} }

func (soloLock) Hold() bool          { return true }
func (soloLock) Held() bool          { return true }
func (soloLock) Publish(State)       {}
func (soloLock) Peek() (State, bool) { return State{}, false }
