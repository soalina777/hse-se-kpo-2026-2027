package payments

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/events"
	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/platform"
)

func (s Service) StoreRequest(ctx context.Context, event events.Request) error {
	_, err := s.DB.Exec(ctx, `
		INSERT INTO inbox (order_id, user_id, amount) VALUES ($1, $2, $3)
		ON CONFLICT (order_id) DO NOTHING
	`, event.OrderID, event.UserID, event.Amount)
	return err
}

func (s Service) Process(ctx context.Context) {
	platform.Repeat(ctx, "payments inbox", time.Second, func(ctx context.Context) error {
		for ctx.Err() == nil {
			operation, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := s.processOne(operation)
			cancel()
			if errors.Is(err, pgx.ErrNoRows) {
				platform.Pause(ctx, 200*time.Millisecond)
				continue
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (s Service) processOne(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var event events.Request
		err := tx.QueryRow(ctx, `
			SELECT order_id, user_id, amount FROM inbox WHERE processed_at IS NULL
			ORDER BY received_at, order_id LIMIT 1 FOR UPDATE SKIP LOCKED
		`).Scan(&event.OrderID, &event.UserID, &event.Amount)
		if err != nil {
			return err
		}

		tag, err := tx.Exec(ctx, `
			UPDATE accounts SET balance = balance - $1 WHERE user_id = $2 AND balance >= $1
		`, event.Amount, event.UserID)
		if err != nil {
			return err
		}

		status := events.Cancelled
		if tag.RowsAffected() == 1 {
			status = events.Finished
		}
		body, err := json.Marshal(events.Result{OrderID: event.OrderID, Status: status})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO outbox (id, body) VALUES ($1, $2)", event.OrderID, body); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE inbox SET processed_at = now() WHERE order_id = $1", event.OrderID)
		return err
	})
}
