package orders

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/events"
	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/platform"
)

//go:embed schema.sql
var Schema string

type Service struct {
	DB *pgxpool.Pool
}

type order struct {
	ID          string `json:"id"`
	UserID      string `json:"user_id"`
	Amount      int64  `json:"amount"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

type draft struct {
	Amount      int64  `json:"amount"`
	Description string `json:"description"`
}

func (s Service) Handler() http.Handler {
	router := http.NewServeMux()
	router.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	router.HandleFunc("POST /orders", s.create)
	router.HandleFunc("GET /orders", s.list)
	router.HandleFunc("GET /orders/{id}", s.get)
	return router
}

func (s Service) create(w http.ResponseWriter, r *http.Request) {
	user, ok := platform.User(w, r)
	if !ok {
		return
	}

	var input draft
	if !platform.Decode(w, r, &input) {
		return
	}
	input.Description = strings.TrimSpace(input.Description)
	if input.Amount <= 0 || input.Description == "" || len(input.Description) > 1024 || strings.ContainsRune(input.Description, 0) {
		platform.Error(w, http.StatusBadRequest, "positive amount and description (1–1024 bytes) are required")
		return
	}

	var key [16]byte
	if _, err := rand.Read(key[:]); err != nil {
		platform.Internal(w, err)
		return
	}

	item := order{hex.EncodeToString(key[:]), user, input.Amount, input.Description, events.New}
	if err := s.save(r.Context(), item); err != nil {
		platform.Internal(w, err)
		return
	}

	w.Header().Set("Location", "/orders/"+item.ID)
	platform.JSON(w, http.StatusCreated, item)
}

func (s Service) save(ctx context.Context, item order) error {
	body, err := json.Marshal(events.Request{OrderID: item.ID, UserID: item.UserID, Amount: item.Amount})
	if err != nil {
		return err
	}

	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO orders (id, user_id, amount, description, status)
			VALUES ($1, $2, $3, $4, $5)
		`, item.ID, item.UserID, item.Amount, item.Description, item.Status)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO outbox (id, body) VALUES ($1, $2)", item.ID, body)
		return err
	})
}

func (s Service) list(w http.ResponseWriter, r *http.Request) {
	user, ok := platform.User(w, r)
	if !ok {
		return
	}
	rows, err := s.DB.Query(r.Context(), `
		SELECT id, user_id, amount, description, status FROM orders
		WHERE user_id = $1 ORDER BY created_at DESC, id DESC
	`, user)
	if err != nil {
		platform.Internal(w, err)
		return
	}
	defer rows.Close()

	items := make([]order, 0)
	for rows.Next() {
		var item order
		if err := rows.Scan(&item.ID, &item.UserID, &item.Amount, &item.Description, &item.Status); err != nil {
			platform.Internal(w, err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		platform.Internal(w, err)
		return
	}

	platform.JSON(w, http.StatusOK, items)
}

func (s Service) get(w http.ResponseWriter, r *http.Request) {
	user, ok := platform.User(w, r)
	if !ok {
		return
	}

	var item order
	err := s.DB.QueryRow(r.Context(), `
		SELECT id, user_id, amount, description, status FROM orders WHERE id = $1 AND user_id = $2
	`, r.PathValue("id"), user).Scan(&item.ID, &item.UserID, &item.Amount, &item.Description, &item.Status)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		platform.Error(w, http.StatusNotFound, "order not found")
	case err != nil:
		platform.Internal(w, err)
	default:
		platform.JSON(w, http.StatusOK, item)
	}
}

func (s Service) ApplyResult(ctx context.Context, event events.Result) error {
	_, err := s.DB.Exec(ctx, "UPDATE orders SET status = $1 WHERE id = $2 AND status = 'NEW'", event.Status, event.OrderID)
	return err
}
