package expense_test

import (
	"errors"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"tinh-tien-api/internal/domain/expense"
)

func newService(t *testing.T) *expense.Service {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&expense.Expense{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return expense.NewService(expense.NewRepository(db))
}

func ptr[T any](v T) *T { return &v }

func TestExpenseInput(t *testing.T) {
	svc := newService(t)
	for name, tt := range map[string]struct {
		req  expense.CreateExpenseRequest
		want error
	}{
		"negative": {expense.CreateExpenseRequest{Amount: -5}, expense.ErrInvalidAmount},
		"zero":     {expense.CreateExpenseRequest{}, expense.ErrInvalidAmount},
		"category": {expense.CreateExpenseRequest{Amount: 5, Category: "foo"}, expense.ErrInvalidCategory},
		"date":     {expense.CreateExpenseRequest{Amount: 5, ExpenseDate: "29/12/2026"}, expense.ErrInvalidDate},
	} {
		if _, err := svc.Create(tt.req, "u"); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tt.want)
		}
	}

	e, err := svc.Create(expense.CreateExpenseRequest{Amount: 5000}, "u")
	if err != nil || e.Category != expense.CategoryOther {
		t.Fatalf("create: %+v, %v", e, err)
	}
	id := e.ID.String()
	if _, err := svc.Update(id, expense.UpdateExpenseRequest{Amount: ptr(int64(-1))}); !errors.Is(err, expense.ErrInvalidAmount) {
		t.Errorf("update: err = %v, want ErrInvalidAmount", err)
	}
	if got, _ := svc.Get(id); got.Amount != 5000 {
		t.Errorf("amount = %d after a refused update, want 5000", got.Amount)
	}
	if err := svc.Delete(id); err != nil {
		t.Errorf("delete: %v", err)
	}
	if err := svc.Delete(id); !errors.Is(err, expense.ErrNotFound) {
		t.Errorf("delete again: err = %v, want ErrNotFound", err)
	}
}
