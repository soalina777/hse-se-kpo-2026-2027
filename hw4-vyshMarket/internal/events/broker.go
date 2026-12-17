package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/platform"
)

func connect(ctx context.Context, url, queue string) (*amqp.Connection, *amqp.Channel, error) {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	config := amqp.Config{
		Heartbeat: 10 * time.Second,
		Dial: func(network, address string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, address)
			if err == nil {
				err = conn.SetDeadline(time.Now().Add(5 * time.Second))
				if err != nil {
					conn.Close()
				}
			}
			return conn, err
		},
	}

	conn, err := amqp.DialConfig(url, config)
	if err != nil {
		return nil, nil, err
	}
	channel, err := conn.Channel()
	if err == nil {
		_, err = channel.QueueDeclare(queue, true, false, false, false, nil)
	}
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	return conn, channel, nil
}

func Relay(ctx context.Context, db *pgxpool.Pool, url, queue string) {
	platform.Repeat(ctx, "outbox "+queue, time.Second, func(ctx context.Context) error {
		conn, channel, err := connect(ctx, url, queue)
		if err != nil {
			return err
		}
		defer conn.Close()
		if err := channel.Confirm(false); err != nil {
			return err
		}

		returns := channel.NotifyReturn(make(chan amqp.Return, 1))
		closed := channel.NotifyClose(make(chan *amqp.Error, 1))
		for ctx.Err() == nil {
			select {
			case <-closed:
				return errors.New("publisher channel closed")
			default:
			}

			found, err := relayOne(ctx, db, channel, queue, returns)
			if err != nil {
				return err
			}
			if !found && !platform.Pause(ctx, 200*time.Millisecond) {
				break
			}
		}
		return nil
	})
}

func relayOne(ctx context.Context, db *pgxpool.Pool, channel *amqp.Channel, queue string, returns <-chan amqp.Return) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(context.Background())
	var id string
	var body []byte
	err = tx.QueryRow(ctx, `
		SELECT id, body FROM outbox WHERE sent_at IS NULL
		ORDER BY created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED
	`).Scan(&id, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	confirmation, err := channel.PublishWithDeferredConfirmWithContext(ctx, "", queue, true, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    id,
		Type:         queue,
		Body:         body,
	})
	if err != nil {
		return false, err
	}
	ack, err := confirmation.WaitContext(ctx)
	if err != nil {
		return false, err
	}
	select {
	case returned, ok := <-returns:
		if ok {
			return false, fmt.Errorf("unroutable message %s: %s", returned.MessageId, returned.ReplyText)
		}
	default:
	}
	if !ack {
		return false, errors.New("publish was not confirmed")
	}
	if _, err := tx.Exec(ctx, "UPDATE outbox SET sent_at = now() WHERE id = $1", id); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func Consume[T any](ctx context.Context, url, queue string, valid func(T) bool, handle func(context.Context, T) error) {
	platform.Repeat(ctx, "consumer "+queue, time.Second, func(ctx context.Context) error {
		conn, channel, err := connect(ctx, url, queue)
		if err != nil {
			return err
		}
		defer conn.Close()
		if err := channel.Qos(1, 0, false); err != nil {
			return err
		}
		deliveries, err := channel.ConsumeWithContext(ctx, queue, "", false, false, false, false, nil)
		if err != nil {
			return err
		}

		for delivery := range deliveries {
			var event T
			if err := json.Unmarshal(delivery.Body, &event); err != nil || !valid(event) {
				log.Printf("%s: rejecting invalid message %q", queue, delivery.MessageId)
				if err := delivery.Reject(false); err != nil {
					return err
				}
				continue
			}
			operation, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := handle(operation, event)
			cancel()
			if err != nil {
				// Closing the connection requeues the unacknowledged message.
				return err
			}
			if err := delivery.Ack(false); err != nil {
				return err
			}
		}
		return errors.New("consumer stopped")
	})
}
