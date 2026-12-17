package payments

import (
	_ "embed"
	"errors"
	"math"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/soalina777/hse-se-kpo-2026-2027/hw4-vyshMarket/internal/platform"
)

//go:embed schema.sql
var Schema string

type Service struct {
	DB *pgxpool.Pool
}

type account struct {
	UserID  string `json:"user_id"`
	Balance int64  `json:"balance"`
}

func (s Service) Handler() http.Handler {
	router := http.NewServeMux()
	router.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	router.HandleFunc("POST /accounts", s.create)
	router.HandleFunc("GET /accounts/balance", s.balance)
	router.HandleFunc("POST /accounts/top-up", s.topUp)
	return router
}

func (s Service) create(w http.ResponseWriter, r *http.Request) {
	user, ok := platform.User(w, r)
	if !ok {
		return
	}

	tag, err := s.DB.Exec(r.Context(), "INSERT INTO accounts (user_id) VALUES ($1) ON CONFLICT DO NOTHING", user)
	switch {
	case err != nil:
		platform.Internal(w, err)
	case tag.RowsAffected() == 0:
		platform.Error(w, http.StatusConflict, "account already exists")
	default:
		platform.JSON(w, http.StatusCreated, account{UserID: user})
	}
}

func (s Service) balance(w http.ResponseWriter, r *http.Request) {
	user, ok := platform.User(w, r)
	if !ok {
		return
	}

	result := account{UserID: user}
	err := s.DB.QueryRow(r.Context(), "SELECT balance FROM accounts WHERE user_id = $1", user).Scan(&result.Balance)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		platform.Error(w, http.StatusNotFound, "account not found")
	case err != nil:
		platform.Internal(w, err)
	default:
		platform.JSON(w, http.StatusOK, result)
	}
}

func (s Service) topUp(w http.ResponseWriter, r *http.Request) {
	user, ok := platform.User(w, r)
	if !ok {
		return
	}

	var input struct {
		Amount int64 `json:"amount"`
	}
	if !platform.Decode(w, r, &input) {
		return
	}
	if input.Amount <= 0 {
		platform.Error(w, http.StatusBadRequest, "amount must be positive")
		return
	}

	// Classify a skipped update using the same snapshot as the update itself.
	var balance *int64
	var exists bool
	err := s.DB.QueryRow(r.Context(), `
		WITH updated AS (
			UPDATE accounts SET balance = balance + $1
			WHERE user_id = $2 AND balance <= $3
			RETURNING balance
		)
		SELECT (SELECT balance FROM updated),
		       EXISTS (SELECT 1 FROM accounts WHERE user_id = $2)
	`, input.Amount, user, int64(math.MaxInt64)-input.Amount).Scan(&balance, &exists)
	switch {
	case err != nil:
		platform.Internal(w, err)
	case balance != nil:
		platform.JSON(w, http.StatusOK, account{UserID: user, Balance: *balance})
	case !exists:
		platform.Error(w, http.StatusNotFound, "account not found")
	default:
		platform.Error(w, http.StatusConflict, "balance limit exceeded")
	}
}
