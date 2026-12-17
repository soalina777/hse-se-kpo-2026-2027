package main

import (
	"log"

	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/events"
	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/orders"
	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/platform"
)

func main() {
	ctx, cancel := platform.Context()
	defer cancel()

	db, err := platform.Database(ctx, orders.Schema)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	service := orders.Service{DB: db}
	broker := platform.Env("AMQP_URL", "amqp://guest:guest@localhost:5672/")

	go events.Relay(ctx, db, broker, events.Requests)
	go events.Consume(ctx, broker, events.Results, func(message events.Result) bool {
		return events.ValidOrderID(message.OrderID) &&
			(message.Status == events.Finished || message.Status == events.Cancelled)
	}, service.ApplyResult)

	platform.Run(platform.Server(platform.Env("HTTP_ADDR", ":8080"), service.Handler()), ctx)
}
