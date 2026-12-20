package activity

import (
	"context"
	"sync"
)

type accountWorkerPool struct {
	executor *taskExecutor
	refs     int
}

type AccountWorkerPools struct {
	mu    sync.Mutex
	pools map[string]*accountWorkerPool
}

func NewAccountWorkerPools() *AccountWorkerPools {
	return &AccountWorkerPools{pools: map[string]*accountWorkerPool{}}
}

func (pools *AccountWorkerPools) acquire(ctx context.Context, activity *XXTActivity) (*taskExecutor, func(), error) {
	key := activity.User.AccountID
	pools.mu.Lock()
	pool := pools.pools[key]
	if pool == nil {
		pool = &accountWorkerPool{executor: newTaskExecutor(activity, activity.taskWorkerCount())}
		pool.executor.activity = &XXTActivity{createWorkerSession: activity.createWorkerSession}
		pools.pools[key] = pool
	}
	pool.refs++
	pools.mu.Unlock()
	release := func() {
		pools.mu.Lock()
		pool.refs--
		if pool.refs == 0 {
			delete(pools.pools, key)
			pool.executor.close()
		}
		pools.mu.Unlock()
	}
	if err := pool.executor.start(ctx); err != nil {
		release()
		return nil, nil, err
	}
	return pool.executor, release, nil
}
