package db_test

import (
	"context"
	"sync"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/db/dbtest"
)

// Several instances starting together all migrate the same fresh database;
// without a lock they race and the losers fail to start.
func TestInstancesStartingTogetherAllMigrate(t *testing.T) {
	url := dbtest.New(t)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			conn, err := db.Open(context.Background(), url)
			if err == nil {
				conn.Close()
			}
			errs[i] = err
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("instance %d: %v", i, err)
		}
	}
}
