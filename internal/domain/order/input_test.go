package order_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"tinh-tien-api/internal/domain/customer"
	"tinh-tien-api/internal/domain/order"
)

func ptr[T any](v T) *T { return &v }

func one(id string, quantity float64) []order.OrderItemRequest {
	return []order.OrderItemRequest{{ProductID: id, Quantity: quantity}}
}

func TestCreateRefusesBadInput(t *testing.T) {
	s := newShop(t)
	p := s.product("Cà chua", 10)
	for name, tt := range map[string]struct {
		change func(*order.CreateOrderRequest)
		want   error
	}{
		"negative quantity": {func(r *order.CreateOrderRequest) { r.Items = one(p, -3) }, order.ErrInvalidItem},
		"zero quantity":     {func(r *order.CreateOrderRequest) { r.Items = one(p, 0) }, order.ErrInvalidItem},
		"negative price":    {func(r *order.CreateOrderRequest) { r.Items[0].UnitPrice = ptr(int64(-1)) }, order.ErrInvalidItem},
		"status":            {func(r *order.CreateOrderRequest) { r.Status = "foo" }, order.ErrInvalidOrder},
		"fulfillment":       {func(r *order.CreateOrderRequest) { r.FulfillmentType = "foo" }, order.ErrInvalidOrder},
		"payment method":    {func(r *order.CreateOrderRequest) { r.PaymentMethod = "foo" }, order.ErrInvalidMethod},
		"unknown customer":  {func(r *order.CreateOrderRequest) { r.CustomerID = ptr(uuid.NewString()) }, customer.ErrNotFound},
		"bad customer id":   {func(r *order.CreateOrderRequest) { r.CustomerID = ptr("abc") }, customer.ErrNotFound},
	} {
		req := order.CreateOrderRequest{Status: order.StatusConfirmed, Items: one(p, 1)}
		tt.change(&req)
		if _, err := s.orders.Create(req, "u"); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tt.want)
		}
	}
	s.wantStock(p, 10)
}

func TestSaleToDeletedCustomerIsKept(t *testing.T) {
	s := newShop(t)
	c := &customer.Customer{Name: "Lan"}
	if err := s.db.Create(c).Error; err != nil {
		t.Fatalf("customer: %v", err)
	}
	s.db.Delete(c)
	req := order.CreateOrderRequest{CustomerID: ptr(c.ID.String()), Items: one(s.product("Cà chua", 10), 1)}
	if _, err := s.orders.Create(req, "u"); err != nil {
		t.Errorf("an offline sale must not be lost: %v", err)
	}
}

func TestPaymentMethodAtCreation(t *testing.T) {
	s := newShop(t)
	p := s.product("Cà chua", 10) // 10.000 each
	create := func(method order.PaymentMethod, paid int64) *order.Order {
		t.Helper()
		o, err := s.orders.Create(order.CreateOrderRequest{
			Status: order.StatusConfirmed, Items: one(p, 2), PaymentMethod: method, PaidAmount: &paid,
		}, "u")
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		return o
	}

	o := create(order.PaymentBank, 15000)
	if len(o.Payments) != 1 || o.Payments[0].Method != order.PaymentBank || o.Payments[0].Amount != 15000 {
		t.Errorf("payments = %+v, want one bank transfer of 15000", o.Payments)
	}
	if o.PaidAmount != 15000 || o.BalanceDue != 5000 {
		t.Errorf("paid %d, due %d, want 15000 and 5000", o.PaidAmount, o.BalanceDue)
	}
	if n := len(create(order.PaymentCash, 0).Payments); n != 0 {
		t.Errorf("nothing paid: %d payments, want none", n)
	}
	if n := len(create("", 15000).Payments); n != 0 {
		t.Errorf("no method given: %d payments, want none", n)
	}
}

func TestAddPayment(t *testing.T) {
	s := newShop(t)
	o, err := s.orders.Create(order.CreateOrderRequest{Items: one(s.product("Cà chua", 10), 2), PaidAmount: ptr(int64(0))}, "u")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id := o.ID.String()
	for name, tt := range map[string]struct {
		id   string
		req  order.CreatePaymentRequest
		want error
	}{
		"zero":     {id, order.CreatePaymentRequest{}, order.ErrInvalidAmount},
		"method":   {id, order.CreatePaymentRequest{Amount: 1, Method: "foo"}, order.ErrInvalidMethod},
		"too much": {id, order.CreatePaymentRequest{Amount: 20001}, order.ErrPaymentExceedsTotal},
		"missing":  {uuid.NewString(), order.CreatePaymentRequest{Amount: 1}, order.ErrNotFound},
	} {
		if _, err := s.orders.AddPayment(tt.id, tt.req, "u"); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tt.want)
		}
	}
	got, err := s.orders.AddPayment(id, order.CreatePaymentRequest{Amount: 5000}, "u")
	if err != nil || got.PaidAmount != 5000 || got.BalanceDue != 15000 || len(got.Payments) != 1 || len(got.Items) != 1 {
		t.Errorf("after paying: %+v, %v", got, err)
	}
}
