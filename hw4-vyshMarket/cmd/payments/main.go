package main

import (
	"log"
	"strings"

	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/events"
	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/payments"
	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/platform"
)

func main() {
	ctx, cancel := platform.Context()
	defer cancel()

	db, err := platform.Database(ctx, payments.Schema)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	service := payments.Service{DB: db}
	broker := platform.Env("AMQP_URL", "amqp://guest:guest@localhost:5672/")

	go events.Relay(ctx, db, broker, events.Results)
	go events.Consume(ctx, broker, events.Requests, func(message events.Request) bool {
		return events.ValidOrderID(message.OrderID) && message.Amount > 0 &&
			strings.TrimSpace(message.UserID) != "" && len(message.UserID) <= 128 &&
			!strings.ContainsRune(message.UserID, 0)
	}, service.StoreRequest)
	go service.Process(ctx)

	platform.Run(platform.Server(platform.Env("HTTP_ADDR", ":8080"), service.Handler()), ctx)
}
