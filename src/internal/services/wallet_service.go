package services

import (
	"context"
	"errors"
	"fmt"

	"github.com/ADHFMZ7/crypto-exchange/internal/market"
	"github.com/ADHFMZ7/crypto-exchange/internal/models"
	"github.com/ADHFMZ7/crypto-exchange/internal/stores"
)

type WalletService struct {
	WalletStore *stores.WalletStore

	// Registry is what makes a deposit currency checkable rather than trusted.
	Registry *market.Registry
}

func NewWalletService(walletStore *stores.WalletStore, registry *market.Registry) *WalletService {
	return &WalletService{
		WalletStore: walletStore,
		Registry:    registry,
	}
}

func (service *WalletService) GetWalletByUserID(ctx context.Context, userID int64) (*models.Wallet, error) {
	return service.WalletStore.GetByUserID(ctx, userID)
}

var (
	// ErrUnknownCurrency is returned for a currency the exchange does not list.
	ErrUnknownCurrency = errors.New("unknown currency")
	ErrZeroAmount      = errors.New("amount must be non-zero")
)

// DepositToWallet applies a signed delta to one of the user's balances — a
// withdrawal is the same call with a negative amount.
//
// The currency is validated against the registry rather than taken on trust:
// without that, a typo creates a balance row in a currency nothing can trade,
// and the unique constraint then makes it permanent.
func (service *WalletService) DepositToWallet(ctx context.Context, userID int64, currency string, amount int64) error {

	if _, ok := service.Registry.Currency(currency); !ok {
		return fmt.Errorf("%w: %s", ErrUnknownCurrency, currency)
	}

	if amount == 0 {
		return ErrZeroAmount
	}

	return service.WalletStore.AdjustBalance(ctx, userID, currency, amount)
}
