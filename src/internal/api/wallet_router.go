package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/ADHFMZ7/crypto-exchange/internal/auth"
	"github.com/ADHFMZ7/crypto-exchange/internal/models"
	"github.com/ADHFMZ7/crypto-exchange/internal/services"
	"github.com/ADHFMZ7/crypto-exchange/internal/stores"
)

type WalletRouter struct {
	Services *services.Services
}

func NewWalletRouter(service *services.Services) *WalletRouter {
	return &WalletRouter{Services: service}
}

func (router *WalletRouter) Register(mux *http.ServeMux) {

	mux.Handle(
		"OPTIONS /wallets/",
		http.HandlerFunc(emptyHandler),
	)
	mux.Handle(
		"GET /wallets/me",
		Authenticate(http.HandlerFunc(router.GetWalletSelf)),
	)
	mux.Handle(
		"PATCH /wallets/me",
		Authenticate(http.HandlerFunc(router.DepositToWallet)),
	)
}

func (router *WalletRouter) GetWalletSelf(w http.ResponseWriter, r *http.Request) {
	// GET /wallets/me - get wallet of authenticated user
	// Responses:
	// 200 OK - wallet retrieved successfully
	// 401 Unauthorized - user not authenticated

	ctx := r.Context()
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	wallet, err := router.Services.Wallets.GetWalletByUserID(ctx, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load wallet")
		return
	}

	writeJSON(w, http.StatusOK, wallet)
}

// TODO: We should probably do this as a transaction later
func (router *WalletRouter) DepositToWallet(w http.ResponseWriter, r *http.Request) {
	// PATCH /wallets/me - apply a signed delta to one balance
	// Responses:
	// 200 OK - balance updated
	// 400 Bad Request - invalid request payload
	// 401 Unauthorized - user not authenticated
	// 404 Not Found - unknown currency
	// 422 Unprocessable Entity - insufficient funds

	ctx := r.Context()
	userID, ok := auth.UserIDFromContext(ctx)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var wallet models.BalanceChange
	if err := json.NewDecoder(r.Body).Decode(&wallet); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if wallet.Currency == "" {
		writeError(w, http.StatusBadRequest, "currency is required")
		return
	}

	err := router.Services.Wallets.DepositToWallet(ctx, userID, wallet.Currency, wallet.Amount)
	switch {
	case err == nil:
	case errors.Is(err, services.ErrUnknownCurrency):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, services.ErrZeroAmount):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, stores.ErrInsufficientFunds):
		writeError(w, http.StatusUnprocessableEntity, "insufficient funds")
	default:
		writeError(w, http.StatusInternalServerError, "could not update balance")
	}

	// For now we just return success, but later we will return tx id.
}
