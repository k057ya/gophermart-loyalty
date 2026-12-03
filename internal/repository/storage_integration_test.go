//go:build integration

package repository_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/k057ya/gophermart-loyalty/internal/model"
	"github.com/k057ya/gophermart-loyalty/internal/repository"
	"github.com/k057ya/gophermart-loyalty/internal/testutil"
)

func TestStorageUsersAndTokens(t *testing.T) {
	storage, db := testutil.OpenPostgres(t)
	ctx := t.Context()
	if err := storage.Migrate(db); err != nil {
		t.Fatalf("reapply migrations: %v", err)
	}

	user := createUser(t, storage, "alice")
	duplicate := &model.User{Login: user.Login, PasswordHash: user.PasswordHash}
	if err := storage.UserCreate(ctx, duplicate); !errors.Is(err, repository.ErrLoginTaken) {
		t.Fatalf("create duplicate user = %v, want %v", err, repository.ErrLoginTaken)
	}
	got, err := storage.UserGetByLogin(user.Login)
	if err != nil || got.ID != user.ID || got.Login != user.Login || got.PasswordHash != user.PasswordHash || got.CreatedAt.IsZero() {
		t.Fatalf("get user by login = %+v, %v", got, err)
	}
	if _, err := storage.UserGetByLogin("unknown"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("get unknown login = %v, want %v", err, sql.ErrNoRows)
	}
	token, err := storage.UserCreateToken(ctx, user)
	if err != nil || token == "" {
		t.Fatalf("create token: %v", err)
	}
	got, err = storage.UserGetByToken(ctx, token)
	if err != nil || got.ID != user.ID || got.Login != user.Login || got.PasswordHash != "" {
		t.Fatalf("get user by token: user ID = %d, login = %q, err = %v", got.ID, got.Login, err)
	}
	if _, err := storage.UserGetByToken(ctx, "unknown"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("get unknown token = %v, want %v", err, sql.ErrNoRows)
	}
	if _, err := db.ExecContext(ctx, "UPDATE tokens SET valid_until = NOW() - INTERVAL '1 minute' WHERE user_id = $1", user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.UserGetByToken(ctx, token); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("get expired token = %v, want %v", err, sql.ErrNoRows)
	}
}

func TestStorageOrders(t *testing.T) {
	storage, db := testutil.OpenPostgres(t)
	ctx := t.Context()
	alice := createUser(t, storage, "alice")
	bob := createUser(t, storage, "bob")
	createOrder(t, storage, alice.ID, "00018")
	createOrder(t, storage, alice.ID, "79927398713")
	createOrder(t, storage, bob.ID, "12345678903")

	if created, err := storage.OrderCreate(ctx, "00018", alice.ID); created || err != nil {
		t.Fatalf("same owner retry = %t, %v, want false, nil", created, err)
	}
	if created, err := storage.OrderCreate(ctx, "00018", bob.ID); created || !errors.Is(err, repository.ErrOrderOwnedByAnotherUser) {
		t.Fatalf("different owner retry = %t, %v, want false, %v", created, err, repository.ErrOrderOwnedByAnotherUser)
	}
	if err := storage.OrdersUpdate(ctx, []model.Order{
		{ID: "00018", Status: model.OrderStatusProcessing},
		{ID: "79927398713", Status: model.OrderStatusProcessed, Accrual: "10.5"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := storage.OrdersUpdate(ctx, []model.Order{
		{ID: "00018", Status: model.OrderStatusNew},
		{ID: "79927398713", Status: model.OrderStatusInvalid},
	}); err != nil {
		t.Fatal(err)
	}
	err := storage.OrdersUpdate(ctx, []model.Order{
		{ID: "00018", Status: model.OrderStatusProcessed, Accrual: "20"},
		{ID: "12345678903", Status: "INVALID\x00"},
	})
	if err == nil {
		t.Fatal("expected the batch update with an invalid PostgreSQL text value to fail")
	}
	if _, err := db.ExecContext(ctx, "UPDATE orders SET created_at = NOW() - INTERVAL '1 day' WHERE id = '00018'"); err != nil {
		t.Fatal(err)
	}

	orders, err := storage.OrdersGetForUser(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 2 {
		t.Fatalf("orders = %+v, want two orders", orders)
	}
	if got := orders[0]; got.ID != "79927398713" || got.Status != model.OrderStatusProcessed || got.Accrual != "10.5" {
		t.Errorf("latest order = %+v, want a processed order with accrual 10.5", got)
	}
	if got := orders[1]; got.ID != "00018" || got.Status != model.OrderStatusProcessing || got.Accrual != "" {
		t.Errorf("older order = %+v, want a processing order without accrual", got)
	}
	if !orders[0].CreatedDate.After(orders[1].CreatedDate) {
		t.Error("orders should be sorted from newest to oldest")
	}
}

func TestStorageMigratesExistingAccrual(t *testing.T) {
	storage, db := testutil.OpenPostgres(t)
	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := migrate.NewWithDatabaseInstance("file://migrations", "postgres", driver)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Steps(-1); err != nil {
		t.Fatalf("restore the previous schema: %v", err)
	}
	user := createUser(t, storage, "alice")
	_, err = db.ExecContext(t.Context(), `
		INSERT INTO orders (id, user_id, status, accrual)
		VALUES ('credit-a', $1, 'PROCESSED', 0.10000000000000002),
		       ('credit-b', $1, 'PROCESSED', 0.2),
		       ('pending', $1, 'NEW', NULL)`, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Migrate(db); err != nil {
		t.Fatalf("upgrade existing accruals: %v", err)
	}
	checkBalance(t, storage, user.ID, "0.30000000000000002", "0")

	var accrual sql.NullString
	err = db.QueryRowContext(t.Context(), `SELECT accrual FROM orders WHERE id = 'pending'`).Scan(&accrual)
	if err != nil || accrual.Valid {
		t.Fatalf("pending accrual = %+v, %v, want NULL", accrual, err)
	}
}

func TestStorageClaimsPendingOrders(t *testing.T) {
	storage, db := testutil.OpenPostgres(t)
	ctx := t.Context()
	user := createUser(t, storage, "alice")

	_, err := db.ExecContext(ctx, `
		INSERT INTO orders (id, user_id, status, synced_at) VALUES
			('new', $1, 'NEW', NULL),
			('retry', $1, 'PROCESSING', NOW() - INTERVAL '10 seconds'),
			('fresh', $1, 'PROCESSING', NOW() + INTERVAL '1 hour'),
			('processed', $1, 'PROCESSED', NULL),
			('invalid', $1, 'INVALID', NULL)`, user.ID)
	if err != nil {
		t.Fatal(err)
	}

	var ids []string
	for _, order := range storage.OrdersGetForProcessing(ctx) {
		ids = append(ids, order.ID)
	}
	slices.Sort(ids)
	if want := []string{"new", "retry"}; !slices.Equal(ids, want) {
		t.Fatalf("claimed orders = %v, want %v", ids, want)
	}
	var marked int
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM orders
		WHERE id IN ('new', 'retry') AND synced_at >= created_at`).Scan(&marked)
	if err != nil || marked != 2 {
		t.Fatalf("orders marked as synced = %d, %v, want 2", marked, err)
	}
}

func TestStorageWithdrawals(t *testing.T) {
	storage, db := testutil.OpenPostgres(t)
	ctx := t.Context()
	alice := createUser(t, storage, "alice")
	bob := createUser(t, storage, "bob")
	checkBalance(t, storage, alice.ID, "0", "0")
	creditUser(t, storage, alice.ID, "10.5")

	for _, amount := range []string{"0", "-1", "NaN", "Infinity", "1e131072", "1e-16384"} {
		if err := storage.WithdrawalCreate(ctx, alice.ID, "reject", amount); !errors.Is(err, repository.ErrInvalidWithdrawalAmount) {
			t.Errorf("withdraw %s = %v, want %v", amount, err, repository.ErrInvalidWithdrawalAmount)
		}
	}
	if err := storage.WithdrawalCreate(ctx, alice.ID, "too-much", "10.51"); !errors.Is(err, repository.ErrInsufficientBalance) {
		t.Fatalf("withdraw above balance = %v, want %v", err, repository.ErrInsufficientBalance)
	}
	if err := storage.WithdrawalCreate(ctx, alice.ID, "older", "2.75"); err != nil {
		t.Fatal(err)
	}
	if err := storage.WithdrawalCreate(ctx, alice.ID, "older", "2.750"); err != nil {
		t.Fatalf("retry with the same amount: %v", err)
	}
	if err := storage.WithdrawalCreate(ctx, alice.ID, "older", "3"); !errors.Is(err, repository.ErrWithdrawalOrderUsed) {
		t.Fatalf("retry with another amount = %v, want %v", err, repository.ErrWithdrawalOrderUsed)
	}
	if err := storage.WithdrawalCreate(ctx, bob.ID, "older", "2.75"); !errors.Is(err, repository.ErrWithdrawalOrderUsed) {
		t.Fatalf("reuse another user's withdrawal order = %v, want %v", err, repository.ErrWithdrawalOrderUsed)
	}
	if err := storage.WithdrawalCreate(ctx, alice.ID, "newer", "0.25"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE withdrawals SET processed_at = NOW() - INTERVAL '1 day' WHERE order_id = 'older'"); err != nil {
		t.Fatal(err)
	}
	checkBalance(t, storage, alice.ID, "7.50", "3.00")
	checkBalance(t, storage, bob.ID, "0", "0")

	withdrawals, err := storage.WithdrawalsGetForUser(ctx, alice.ID)
	if err != nil || len(withdrawals) != 2 {
		t.Fatalf("Alice's withdrawals = %+v, %v, want two withdrawals", withdrawals, err)
	}
	if got := withdrawals[0]; got.OrderID != "newer" || got.Sum != "0.25" {
		t.Errorf("latest withdrawal = %+v, want newer at 0.25", got)
	}
	if got := withdrawals[1]; got.OrderID != "older" || got.Sum != "2.75" {
		t.Errorf("older withdrawal = %+v, want older at 2.75", got)
	}
	if !withdrawals[0].ProcessedAt.After(withdrawals[1].ProcessedAt) {
		t.Error("withdrawals should be sorted from newest to oldest")
	}
	withdrawals, err = storage.WithdrawalsGetForUser(ctx, bob.ID)
	if err != nil || len(withdrawals) != 0 {
		t.Fatalf("Bob's withdrawals = %+v, %v, want no withdrawals", withdrawals, err)
	}
}

func TestStorageConcurrentWithdrawalsCannotOverdraw(t *testing.T) {
	storage, _ := testutil.OpenPostgres(t)
	user := createUser(t, storage, "alice")
	creditUser(t, storage, user.ID, "10")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, order := range []string{"first", "second"} {
		go func() {
			<-start
			results <- storage.WithdrawalCreate(ctx, user.ID, order, "7")
		}()
	}
	close(start)

	var succeeded, insufficient int
	for range 2 {
		switch err := <-results; {
		case err == nil:
			succeeded++
		case errors.Is(err, repository.ErrInsufficientBalance):
			insufficient++
		default:
			t.Errorf("unexpected withdrawal error: %v", err)
		}
	}
	if succeeded != 1 || insufficient != 1 {
		t.Fatalf("successful = %d, insufficient = %d, want one of each", succeeded, insufficient)
	}
	checkBalance(t, storage, user.ID, "3", "7")
}

func createUser(t *testing.T, storage *repository.DBStorage, login string) *model.User {
	t.Helper()
	user := &model.User{Login: login, PasswordHash: "stored-hash"}
	if err := storage.UserCreate(t.Context(), user); err != nil || user.ID <= 0 {
		t.Fatalf("create test user %q: ID = %d, err = %v", login, user.ID, err)
	}
	return user
}

func createOrder(t *testing.T, storage *repository.DBStorage, userID int64, number string) {
	t.Helper()
	if created, err := storage.OrderCreate(t.Context(), number, userID); !created || err != nil {
		t.Fatalf("create test order %q: created = %t, err = %v", number, created, err)
	}
}

func creditUser(t *testing.T, storage *repository.DBStorage, userID int64, amount json.Number) {
	t.Helper()
	createOrder(t, storage, userID, "credit")
	if err := storage.OrdersUpdate(t.Context(), []model.Order{
		{ID: "credit", Status: model.OrderStatusProcessed, Accrual: amount},
	}); err != nil {
		t.Fatalf("apply test accrual: %v", err)
	}
}

func checkBalance(t *testing.T, storage *repository.DBStorage, userID int64, current, withdrawn string) {
	t.Helper()
	balance, err := storage.BalanceGetForUser(t.Context(), userID)
	if err != nil {
		t.Fatalf("get balance: %v", err)
	}
	for _, field := range []struct {
		name      string
		got, want string
	}{
		{"current", balance.Current.String(), current},
		{"withdrawn", balance.Withdrawn.String(), withdrawn},
	} {
		got, gotOK := new(big.Rat).SetString(field.got)
		want, wantOK := new(big.Rat).SetString(field.want)
		if !gotOK || !wantOK || got.Cmp(want) != 0 {
			t.Errorf("balance %s = %q, want %q", field.name, field.got, field.want)
		}
	}
}
