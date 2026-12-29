package order_test

import (
	"errors"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"tinh-tien-api/internal/domain/customer"
	"tinh-tien-api/internal/domain/inventory"
	"tinh-tien-api/internal/domain/order"
	"tinh-tien-api/internal/domain/product"
)

type shop struct {
	t      *testing.T
	db     *gorm.DB
	orders *order.Service
	stock  *inventory.Service
}

func newShop(t *testing.T) *shop {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	// Every connection to :memory: is its own database. Work that leaves the
	// order's transaction would need a second one and hang here.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(
		&customer.Customer{}, &product.Unit{}, &product.Category{}, &product.Product{},
		&inventory.Balance{}, &inventory.Movement{},
		&order.Order{}, &order.OrderItem{}, &order.Payment{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	stock := inventory.NewService(inventory.NewRepository(db))
	return &shop{
		t: t, db: db, stock: stock,
		orders: order.NewService(order.NewRepository(db), product.NewRepository(db), stock),
	}
}

func (s *shop) product(name string, quantity float64) string {
	s.t.Helper()
	p := &product.Product{Name: name, Unit: "kg", SellPrice: 10000, Active: true}
	if err := product.NewRepository(s.db).CreateProduct(p); err != nil {
		s.t.Fatalf("create product: %v", err)
	}
	id := p.ID.String()
	if _, err := s.stock.Adjust(inventory.AdjustmentRequest{ProductID: id, Quantity: quantity}, "u"); err != nil {
		s.t.Fatalf("adjust: %v", err)
	}
	return id
}

func (s *shop) wantStock(id string, want float64) {
	s.t.Helper()
	b, err := s.stock.GetBalance(id)
	if err != nil {
		s.t.Fatalf("balance: %v", err)
	}
	if b.Quantity != want {
		s.t.Errorf("stock = %v, want %v", b.Quantity, want)
	}
}

func items(first string, a float64, second string, b float64) []order.OrderItemRequest {
	return []order.OrderItemRequest{{ProductID: first, Quantity: a}, {ProductID: second, Quantity: b}}
}

func TestRefusedOrderLeavesStockAlone(t *testing.T) {
	s := newShop(t)
	plenty, short := s.product("Cà chua", 10), s.product("Rau mùi", 1)

	_, err := s.orders.Create(order.CreateOrderRequest{
		Status: order.StatusConfirmed, Items: items(plenty, 4, short, 2),
	}, "u")
	if !errors.Is(err, inventory.ErrInsufficient) {
		t.Fatalf("err = %v, want insufficient stock", err)
	}
	s.wantStock(plenty, 10)
	s.wantStock(short, 1)
	if _, total, _ := s.orders.List(order.ListQuery{Page: 1}); total != 0 {
		t.Errorf("orders = %d, want none", total)
	}
}

func TestRefusedConfirmationLeavesStockAlone(t *testing.T) {
	s := newShop(t)
	plenty, short := s.product("Cà chua", 10), s.product("Rau mùi", 1)
	draft, err := s.orders.Create(order.CreateOrderRequest{Items: items(plenty, 4, short, 2)}, "u")
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	id := draft.ID.String()

	if _, err := s.orders.UpdateStatus(id, order.UpdateStatusRequest{Status: order.StatusConfirmed}); !errors.Is(err, inventory.ErrInsufficient) {
		t.Fatalf("err = %v, want insufficient stock", err)
	}
	s.wantStock(plenty, 10)
	if o, _ := s.orders.Get(id); o.Status != order.StatusDraft {
		t.Errorf("status = %s, want draft", o.Status)
	}
}

func TestConfirmedOrderTakesStockAndCancelReturnsIt(t *testing.T) {
	s := newShop(t)
	a, b := s.product("Cà chua", 10), s.product("Rau mùi", 1)
	// Backorder: more than what is left may be sold, stock goes below 0.
	o, err := s.orders.Create(order.CreateOrderRequest{
		Status: order.StatusConfirmed, AllowBackorder: true, Items: items(a, 4, b, 2),
	}, "u")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	s.wantStock(a, 6)
	s.wantStock(b, -1)

	if _, err := s.orders.UpdateStatus(o.ID.String(), order.UpdateStatusRequest{Status: order.StatusCancelled}); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	s.wantStock(a, 10)
	s.wantStock(b, 1)
}
