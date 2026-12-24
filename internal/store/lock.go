package store

import (
	"context"
	"os"
	"time"
)

// LockDefinitions serializes creation across site databases because charger
// names must be unique across the data directory. The OS releases the lock
// if the creator exits unexpectedly.
func LockDefinitions(ctx context.Context, dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		unlock, err := tryLockDefinitions(dir)
		if err != nil || unlock != nil {
			return unlock, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
