// Package trial compares the backends of a route with a proposed replacement on
// a small share of real traffic. See docs/design/trials.md.
package trial

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"
)

const (
	MinSharePercent = 1
	// MaxSharePercent keeps at least half of the clients on the current backends.
	MaxSharePercent = 50
	MaxDuration     = 7 * 24 * time.Hour
)

// Side is one half of the comparison.
type Side uint8

const (
	// Current is the side of the backends that are configured for the route.
	Current Side = iota
	// Trial is the side of the backends being tested.
	Trial
)

func (s Side) String() string {
	if s == Trial {
		return "trial"
	}
	return "current"
}

// EndReason says why a trial no longer receives requests.
type EndReason string

const (
	Kept    EndReason = "kept"
	Stopped EndReason = "stopped"
	Expired EndReason = "expired"
	// ShareExceeded means that far more requests than intended took part, most
	// likely because many users share one address.
	ShareExceeded EndReason = "share_exceeded"
	// TooManyErrors means that the trial failed far more often than the current
	// backends, see Definition.MaxErrorIncrease.
	TooManyErrors EndReason = "too_many_errors"
	// ConfigChanged means that the two sides are no longer the ones compared.
	ConfigChanged EndReason = "config_changed"
)

// Definition describes a trial. It must not be modified once the trial runs.
type Definition struct {
	ID     string // set by Start
	Domain string
	Path   string // configured path route, empty for the backends of the host

	CurrentBackendIDs []string
	TrialBackendIDs   []string

	SharePercent int
	// MaxErrorIncrease is how many percentage points the error rate of the trial
	// may exceed that of the current side before the trial ends by itself. 0 means
	// DefaultMaxErrorIncrease, and 100 never ends it.
	MaxErrorIncrease int
	StartedAt        time.Time // set by Start
	Duration         time.Duration
}

// Run is a started trial. Its methods are safe for concurrent use.
type Run struct {
	Definition

	end   atomic.Pointer[End]
	sides [2]recorder
}

// End describes how a trial ended.
type End struct {
	Reason EndReason
	At     time.Time
}

// Start validates a definition and starts the trial. Whether the route and the
// backends exist is for the caller to check.
func Start(d Definition, now time.Time) (*Run, error) {
	if d.SharePercent < MinSharePercent || d.SharePercent > MaxSharePercent {
		return nil, fmt.Errorf("trial share must be between %d and %d percent", MinSharePercent, MaxSharePercent)
	}
	if d.Duration <= 0 || d.Duration > MaxDuration {
		return nil, fmt.Errorf("trial duration must be positive and at most %d days", MaxDuration/(24*time.Hour))
	}
	if d.MaxErrorIncrease == 0 {
		d.MaxErrorIncrease = DefaultMaxErrorIncrease
	}
	if d.MaxErrorIncrease < 1 || d.MaxErrorIncrease > 100 {
		return nil, errors.New("trial error limit must be between 1 and 100 percentage points")
	}
	if len(d.TrialBackendIDs) == 0 {
		return nil, errors.New("trial must define backends")
	}
	current, tested := sortedSet(d.CurrentBackendIDs), sortedSet(d.TrialBackendIDs)
	if len(tested) != len(d.TrialBackendIDs) {
		return nil, errors.New("trial lists a backend twice")
	}
	if slices.Equal(current, tested) {
		return nil, errors.New("trial backends are the same as the current ones")
	}

	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return nil, fmt.Errorf("create trial id: %w", err)
	}
	d.ID = hex.EncodeToString(id)
	d.StartedAt = now
	d.CurrentBackendIDs = slices.Clone(d.CurrentBackendIDs)
	d.TrialBackendIDs = slices.Clone(d.TrialBackendIDs)
	return &Run{Definition: d}, nil
}

func sortedSet(ids []string) []string {
	sorted := slices.Sorted(slices.Values(ids))
	return slices.Compact(sorted)
}

// Ended returns how the trial ended, or nil while it is running. A trial expires
// when it is first looked at after its duration, so that no timer is needed.
func (r *Run) Ended(now time.Time) *End {
	if deadline := r.StartedAt.Add(r.Duration); r.end.Load() == nil && !now.Before(deadline) {
		r.Finish(Expired, deadline)
	}
	return r.end.Load()
}

// CanKeep reports whether the tested backends may still replace the current
// ones. A trial that ran its full time can be judged afterwards.
func (r *Run) CanKeep(now time.Time) bool {
	end := r.Ended(now)
	return end == nil || end.Reason == Expired
}

// Finish ends the trial and reports whether the reason was recorded. The first
// reason wins, with two exceptions: an expired trial can still be kept or become
// outdated, and Kept always applies, because by then the change has been saved.
func (r *Run) Finish(reason EndReason, at time.Time) bool {
	next := &End{Reason: reason, At: at}
	for {
		previous := r.end.Load()
		if previous != nil {
			outdated := previous.Reason == Expired && reason == ConfigChanged
			keep := previous.Reason != Kept && reason == Kept
			if !outdated && !keep {
				return false
			}
		}
		if r.end.CompareAndSwap(previous, next) {
			return true
		}
	}
}

// Assignment is the place of a client in a trial.
type Assignment struct {
	Side   Side
	client uint64
}

// Assign decides which side serves a client. The same client always gets the same
// answer within a trial, without any stored state. Another trial has another ID
// and selects other clients.
func (r *Run) Assign(clientAddress string) Assignment {
	const steps = 10_000
	sum := sha256.Sum256([]byte(r.ID + "\x00" + clientKey(clientAddress)))

	// Separate parts of the hash, so that the clients of one side do not share
	// any bits of the identity they are counted by.
	assignment := Assignment{client: binary.BigEndian.Uint64(sum[8:])}
	if binary.BigEndian.Uint64(sum[:])%steps < uint64(r.SharePercent)*steps/100 {
		assignment.Side = Trial
	}
	return assignment
}

// clientKey reduces an address to the part that stays the same for a client.
// IPv6 devices regularly change the lower 64 bits.
func clientKey(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is4() {
		return ip.String()
	}
	prefix, err := ip.Prefix(64)
	if err != nil {
		return address
	}
	return prefix.String()
}
