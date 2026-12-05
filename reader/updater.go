package reader

import (
	"context"
	"sync"
	"time"
)

// Updater runs the library update now and then, one run at a time
type Updater struct {
	// Run updates the library, returning its output's last lines and the error
	Run   func(ctx context.Context) (string, error)
	Every time.Duration

	mu      sync.Mutex
	running bool
	last    time.Time
	next    time.Time
	output  string
	failed  bool
	kick    chan struct{}
}

// Status is what the reader shows of the updates
type Status struct {
	Enabled bool      `json:"enabled"`
	Running bool      `json:"running"`
	Last    time.Time `json:"last"`
	Next    time.Time `json:"next"`
	Failed  bool      `json:"failed"`
	Output  string    `json:"output"`
}

// Start runs the loop until ctx ends: one run at once, then one every Every
// (never, when Every is 0, but Now still starts one)
func (u *Updater) Start(ctx context.Context) {
	u.mu.Lock()
	u.kick = make(chan struct{}, 1)
	u.mu.Unlock()
	go func() {
		var tick <-chan time.Time
		if u.Every > 0 {
			t := time.NewTicker(u.Every)
			defer t.Stop()
			tick = t.C
			u.run(ctx)
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick:
				u.run(ctx)
			case <-u.kick:
				u.run(ctx)
			}
		}
	}()
}

// Now asks for a run; false when one is already running
func (u *Updater) Now() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running || u.kick == nil {
		return false
	}
	select {
	case u.kick <- struct{}{}:
	default:
	}
	return true
}

func (u *Updater) run(ctx context.Context) {
	u.mu.Lock()
	u.running = true
	u.mu.Unlock()

	out, err := u.Run(ctx)

	u.mu.Lock()
	u.running = false
	u.last = time.Now()
	if u.Every > 0 {
		u.next = u.last.Add(u.Every)
	}
	u.output, u.failed = out, err != nil
	u.mu.Unlock()
}

// Status reports the last run and the next one
func (u *Updater) Status() Status {
	if u == nil {
		return Status{}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return Status{Enabled: true, Running: u.running, Last: u.last, Next: u.next, Failed: u.failed, Output: u.output}
}
