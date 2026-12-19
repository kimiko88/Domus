package failover

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ErrLeaseHeld is returned when another node holds a non-expired lease.
var ErrLeaseHeld = errors.New("failover: lease is held by another node")

// ErrFenced is returned when an operation carries a stale fencing epoch:
// a newer leader has taken over and the old leader must not write.
var ErrFenced = errors.New("failover: stale fencing epoch, a newer leader holds the lease")

// LeaseRecord is the persisted leadership lease. Epoch is monotonic: every
// change of holder increments it, so any writer still carrying an older
// epoch can be fenced off.
type LeaseRecord struct {
	Holder    string    `json:"holder"`
	Epoch     int64     `json:"epoch"`
	ExpiresAt time.Time `json:"expires_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// FileLease is a leadership lease stored in a JSON file. It coordinates
// processes that share the file (same host, or shared storage mounted on
// both hubs). It is NOT a consensus protocol: on two independent disks it
// cannot prevent split-brain, and Domus does not claim otherwise. Within
// its scope it provides real mutual exclusion + fencing epochs, which is
// the local base a future replicated HA builds on.
type FileLease struct {
	Path string
	// Now is replaceable in tests.
	Now func() time.Time
}

func (l *FileLease) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now().UTC()
}

// withLock runs fn under an exclusive lock file (O_EXCL create), breaking
// locks abandoned for >10s (crashed holder mid-update).
func (l *FileLease) withLock(fn func() error) error {
	if dir := filepath.Dir(l.Path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	lockPath := l.Path + ".lock"
	deadline := time.Now().Add(5 * time.Second)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			defer os.Remove(lockPath)
			return fn()
		}
		if !os.IsExist(err) {
			return err
		}
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 10*time.Second {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("failover: lease lock %s busy", lockPath)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (l *FileLease) read() (LeaseRecord, error) {
	data, err := os.ReadFile(l.Path)
	if os.IsNotExist(err) {
		return LeaseRecord{}, nil
	}
	if err != nil {
		return LeaseRecord{}, err
	}
	var rec LeaseRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return LeaseRecord{}, fmt.Errorf("failover: corrupt lease file %s: %w", l.Path, err)
	}
	return rec, nil
}

func (l *FileLease) write(rec LeaseRecord) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	tmp := l.Path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.Path)
}

// Current returns the stored record (zero value when no lease exists).
func (l *FileLease) Current() (LeaseRecord, error) {
	var rec LeaseRecord
	err := l.withLock(func() error {
		var err error
		rec, err = l.read()
		return err
	})
	return rec, err
}

// Acquire takes the lease for holder if it is free, expired, or already
// held by holder. A change of holder increments the fencing epoch.
func (l *FileLease) Acquire(holder string, ttl time.Duration) (LeaseRecord, error) {
	var out LeaseRecord
	err := l.withLock(func() error {
		rec, err := l.read()
		if err != nil {
			return err
		}
		now := l.now()
		if rec.Holder != "" && rec.Holder != holder && now.Before(rec.ExpiresAt) {
			return fmt.Errorf("%w: held by %s until %s (epoch %d)", ErrLeaseHeld, rec.Holder, rec.ExpiresAt.Format(time.RFC3339), rec.Epoch)
		}
		epoch := rec.Epoch
		if rec.Holder != holder {
			epoch++
		}
		out = LeaseRecord{Holder: holder, Epoch: epoch, ExpiresAt: now.Add(ttl), UpdatedAt: now}
		return l.write(out)
	})
	return out, err
}

// Renew extends the lease; it fails with ErrFenced if holder/epoch no
// longer match (someone else took over).
func (l *FileLease) Renew(holder string, epoch int64, ttl time.Duration) (LeaseRecord, error) {
	var out LeaseRecord
	err := l.withLock(func() error {
		rec, err := l.read()
		if err != nil {
			return err
		}
		if rec.Holder != holder || rec.Epoch != epoch {
			return fmt.Errorf("%w: lease now held by %q epoch %d", ErrFenced, rec.Holder, rec.Epoch)
		}
		now := l.now()
		out = LeaseRecord{Holder: holder, Epoch: epoch, ExpiresAt: now.Add(ttl), UpdatedAt: now}
		return l.write(out)
	})
	return out, err
}

// Release gives up the lease if holder/epoch still match. The epoch is
// preserved so the next holder fences at epoch+1.
func (l *FileLease) Release(holder string, epoch int64) error {
	return l.withLock(func() error {
		rec, err := l.read()
		if err != nil {
			return err
		}
		if rec.Holder != holder || rec.Epoch != epoch {
			return fmt.Errorf("%w: lease now held by %q epoch %d", ErrFenced, rec.Holder, rec.Epoch)
		}
		now := l.now()
		return l.write(LeaseRecord{Holder: "", Epoch: epoch, ExpiresAt: now, UpdatedAt: now})
	})
}

// CheckFence reports whether (holder, epoch) is still the current,
// non-expired lease holder. Writers must check this before acting as
// leader; a false result means "you have been fenced, stop".
func (l *FileLease) CheckFence(holder string, epoch int64) bool {
	rec, err := l.Current()
	if err != nil {
		return false
	}
	return rec.Holder == holder && rec.Epoch == epoch && l.now().Before(rec.ExpiresAt)
}
