package main

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const scheduleWriteLockKey = "clinic-schedule-room-appointments"

// beginScheduleWriteTx acquires the process-wide calendar lock before opening
// the transaction. Starting a SERIALIZABLE transaction first would establish
// its snapshot before it waited for the lock, allowing a later writer to read
// a calendar snapshot that predates the schedule operation it waited for.
func beginScheduleWriteTx(ctx context.Context, db *pgxpool.Pool, options pgx.TxOptions) (pgx.Tx, func(), error) {
	conn, err := db.Acquire(ctx)
	if err != nil {
		return nil, nil, err
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(hashtext($1))", scheduleWriteLockKey); err != nil {
		conn.Release()
		return nil, nil, err
	}
	tx, err := conn.BeginTx(ctx, options)
	if err != nil {
		if _, unlockErr := conn.Exec(context.Background(), "SELECT pg_advisory_unlock(hashtext($1))", scheduleWriteLockKey); unlockErr != nil {
			_ = conn.Hijack().Close(context.Background())
		} else {
			conn.Release()
		}
		return nil, nil, err
	}

	cleanup := func() {
		_ = tx.Rollback(context.Background())
		if _, unlockErr := conn.Exec(context.Background(), "SELECT pg_advisory_unlock(hashtext($1))", scheduleWriteLockKey); unlockErr != nil {
			// Never return a connection to the pool while it may still own the
			// session-level lock.
			_ = conn.Hijack().Close(context.Background())
			return
		}
		conn.Release()
	}
	return tx, cleanup, nil
}
