package main

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"

	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/platform"
)

func proxy(name, fallback string) http.Handler {
	target, err := url.Parse(platform.Env(name, fallback))
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
		log.Fatalf("invalid upstream URL in %s", name)
	}

	handler := httputil.NewSingleHostReverseProxy(target)
	handler.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, err error) {
		log.Print(err)
		platform.Error(w, http.StatusBadGateway, "service unavailable")
	}
	return handler
}

func main() {
	ctx, cancel := platform.Context()
	defer cancel()

	router := http.NewServeMux()
	orders := proxy("ORDERS_URL", "http://localhost:8081")
	payments := proxy("PAYMENTS_URL", "http://localhost:8082")

	router.Handle("/orders", orders)
	router.Handle("/orders/", orders)
	router.Handle("/accounts", payments)
	router.Handle("/accounts/", payments)

	platform.Run(platform.Server(platform.Env("HTTP_ADDR", ":8080"), router), ctx)
}
