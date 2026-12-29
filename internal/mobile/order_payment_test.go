package mobile

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"tinh-tien-api/internal/domain/auth"
	"tinh-tien-api/internal/domain/customer"
	"tinh-tien-api/internal/domain/order"
	"tinh-tien-api/internal/domain/product"
)

// An order sold on credit from the app is owed in full, then paid off later.
func TestSellOnCreditThenCollect(t *testing.T) {
	db := openTestDB(t, &customer.Customer{}, &product.Category{}, &product.Unit{}, &product.Product{},
		&product.ProductCategory{}, &order.Order{}, &order.OrderItem{}, &order.Payment{})
	p := product.Product{Name: "Rau", SellPrice: 10000, Active: true}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	h := NewOrderMobileHandler(order.NewService(order.NewRepository(db), product.NewRepository(db), nil),
		customer.NewService(customer.NewRepository(db)), time.UTC)
	r := chi.NewRouter()
	r.Post("/orders", h.Create)
	r.Post("/orders/{id}/payments", h.AddPayment)
	send := func(path, body string) *httptest.ResponseRecorder {
		req := asUser(httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)), uuid.NewString(), auth.RoleStaff)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	id := uuid.NewString()
	w := send("/orders", `{"client_id":"`+id+`","paid_amount":0,"items":[{"product_id":"`+p.ID.String()+`","quantity":3}]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	state := func() (paid, due int64) {
		var o order.Order
		if err := db.First(&o, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		return o.PaidAmount, o.BalanceDue
	}
	if paid, due := state(); paid != 0 || due != 30000 {
		t.Fatalf("on credit: paid %d due %d, want 0 and 30000", paid, due)
	}

	pay := "/orders/" + id + "/payments"
	for _, tc := range []struct {
		name, path, body string
		code             int
	}{
		{"part", pay, `{"amount":10000,"method":"bank_transfer"}`, http.StatusOK},
		{"more than owed", pay, `{"amount":20001}`, http.StatusBadRequest},
		{"zero", pay, `{"amount":0}`, http.StatusBadRequest},
		{"unknown method", pay, `{"amount":1,"method":"gold"}`, http.StatusBadRequest},
		{"unknown order", "/orders/" + uuid.NewString() + "/payments", `{"amount":1}`, http.StatusNotFound},
		{"the rest", pay, `{"amount":20000}`, http.StatusOK},
	} {
		if w := send(tc.path, tc.body); w.Code != tc.code {
			t.Errorf("%s: %d %s, want %d", tc.name, w.Code, w.Body, tc.code)
		}
	}
	if paid, due := state(); paid != 30000 || due != 0 {
		t.Errorf("paid off: paid %d due %d, want 30000 and 0", paid, due)
	}

	db.Model(&order.Order{}).Where("id = ?", id).
		Updates(map[string]any{"status": order.StatusCancelled, "paid_amount": 0, "balance_due": 30000})
	if w := send(pay, `{"amount":1}`); w.Code != http.StatusConflict {
		t.Errorf("cancelled: %d, want 409", w.Code)
	}
}
