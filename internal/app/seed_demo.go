package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	drivermysql "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"tinh-tien-api/internal/domain/auth"
	"tinh-tien-api/internal/domain/crop"
	"tinh-tien-api/internal/domain/customer"
	"tinh-tien-api/internal/domain/expense"
	"tinh-tien-api/internal/domain/feedback"
	"tinh-tien-api/internal/domain/inventory"
	"tinh-tien-api/internal/domain/media"
	"tinh-tien-api/internal/domain/notification"
	"tinh-tien-api/internal/domain/order"
	"tinh-tien-api/internal/domain/planting"
	"tinh-tien-api/internal/domain/product"
	"tinh-tien-api/internal/domain/settings"
	"tinh-tien-api/internal/pkg/config"
	"tinh-tien-api/internal/pkg/db"
	"tinh-tien-api/internal/pkg/model"
)

// Demo data for local API testing (`make seed-demo`). Every run empties the
// database and loads the same records again, with fixed ids: the examples in
// api/openapi.yaml use those ids, so keep both in step. Dates are relative to
// the day it runs, so "today" and "this month" always have data.

// ErrNotDemoDatabase protects real data: SeedDemo wipes the database.
var ErrNotDemoDatabase = errors.New("demo seed only runs on a database whose name ends with _demo or _test")

// DemoAccount is a login created by SeedDemo.
type DemoAccount struct {
	Username, Phone, Password, FullName string
	Role                                auth.Role
	Active                              bool
}

// DemoAccounts are documented in api/openapi.yaml and on the /docs page.
var DemoAccounts = []DemoAccount{
	{"owner", "0901000001", "owner123", "Nguyễn Văn Chủ", auth.RoleOwner, true},
	{"nhanvien", "0901000002", "staff123", "Trần Thị Nhân Viên", auth.RoleStaff, true},
	{"nghiviec", "0901000003", "locked123", "Lê Văn Nghỉ", auth.RoleStaff, false},
}

// Kinds of demo ids: the first hex digit tells what a record is.
const (
	demoUser     = "1"
	demoCategory = "2"
	demoUnit     = "3"
	demoProduct  = "4"
	demoCustomer = "5"
	demoOrder    = "6"
	demoPlot     = "7"
	demoBatch    = "8"
	demoPlanting = "9"
	demoExpense  = "a"
	demoMedia    = "b"
)

// demoID is the fixed id of the n-th demo record of a kind, e.g.
// 40000000-0000-4000-8000-000000000001 = product 1.
func demoID(kind string, n int) string {
	return fmt.Sprintf("%s0000000-0000-4000-8000-%012d", kind, n)
}

func demoBase(kind string, n int, createdAt time.Time) model.Base {
	return model.Base{ID: uuid.MustParse(demoID(kind, n)), CreatedAt: createdAt, UpdatedAt: createdAt}
}

func ptr[T any](v T) *T { return &v }

// CheckDemoDatabase returns ErrNotDemoDatabase unless name is a throwaway one.
func CheckDemoDatabase(name string) error {
	if strings.HasSuffix(name, "_demo") || strings.HasSuffix(name, "_test") {
		return nil
	}
	return fmt.Errorf("%w (got %q)", ErrNotDemoDatabase, name)
}

// EnsureDemoDatabase creates the demo database of dsn when missing.
func EnsureDemoDatabase(dsn string) error {
	cfg, err := drivermysql.ParseDSN(dsn)
	if err != nil {
		return fmt.Errorf("parse DB_DSN: %w", err)
	}
	if err := CheckDemoDatabase(cfg.DBName); err != nil {
		return err
	}
	name := cfg.DBName
	cfg.DBName = ""
	server, err := db.Connect(cfg.FormatDSN())
	if err != nil {
		return err
	}
	if sqlDB, err := server.DB(); err == nil {
		defer sqlDB.Close()
	}
	quoted := "`" + strings.ReplaceAll(name, "`", "``") + "`"
	return server.Exec("CREATE DATABASE IF NOT EXISTS " + quoted +
		" CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci").Error
}

// SeedDemo empties the (migrated) demo database and loads the demo data.
func SeedDemo(gdb *gorm.DB, cfg *config.Config, now time.Time) error {
	var name string
	if err := gdb.Raw("SELECT DATABASE()").Scan(&name).Error; err != nil {
		return err
	}
	if err := CheckDemoDatabase(name); err != nil {
		return err
	}
	if err := truncateAll(gdb); err != nil {
		return fmt.Errorf("empty demo database: %w", err)
	}
	s := &demoSeeder{cfg: cfg, now: now.In(cfg.Location())}
	return gdb.Transaction(func(tx *gorm.DB) error {
		s.db = tx
		steps := []struct {
			name string
			run  func() error
		}{
			{"settings", s.settings},
			{"users", s.users},
			{"catalog", s.catalog},
			{"customers", s.customers},
			{"farm", s.farm},
			{"stock", s.stock},
			{"orders", s.orders},
			{"expenses", s.expenses},
			{"planting", s.planting},
			{"feedback", s.feedback},
			{"files", s.files},
		}
		for _, step := range steps {
			if err := step.run(); err != nil {
				return fmt.Errorf("demo %s: %w", step.name, err)
			}
		}
		return nil
	})
}

// truncateAll empties every table but the migration log. The tables stay, so
// an API already running on the demo database keeps working.
func truncateAll(gdb *gorm.DB) error {
	return gdb.Connection(func(conn *gorm.DB) error {
		var tables []string
		if err := conn.Raw(`SELECT TABLE_NAME FROM information_schema.TABLES
			WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = 'BASE TABLE'
			AND TABLE_NAME <> 'schema_migrations'`).Scan(&tables).Error; err != nil {
			return err
		}
		if err := conn.Exec("SET FOREIGN_KEY_CHECKS = 0").Error; err != nil {
			return err
		}
		defer conn.Exec("SET FOREIGN_KEY_CHECKS = 1")
		for _, t := range tables {
			if err := conn.Exec("TRUNCATE TABLE `" + t + "`").Error; err != nil {
				return err
			}
		}
		return nil
	})
}

type demoSeeder struct {
	db  *gorm.DB
	cfg *config.Config
	now time.Time // in the shop timezone
}

// day returns the date n days from today as YYYY-MM-DD (n < 0 = past).
func (s *demoSeeder) day(n int) string { return s.now.AddDate(0, 0, n).Format("2006-01-02") }

// date is midnight UTC of that date, as /v1 stores date-only values.
func (s *demoSeeder) date(n int) time.Time {
	d := s.now.AddDate(0, 0, n)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}

// deactivate sets active = false: GORM skips a false on insert because the
// column defaults to true.
func (s *demoSeeder) deactivate(m any, id string) error {
	return s.db.Model(m).Where("id = ?", id).Update("active", false).Error
}

func (s *demoSeeder) settings() error {
	return settings.NewService(settings.NewRepository(s.db)).
		SeedDefaults("Vườn Rau Nhà Mình (demo)", "0901000001", "VND")
}

func (s *demoSeeder) users() error {
	for i, a := range DemoAccounts {
		hash, err := bcrypt.GenerateFromPassword([]byte(a.Password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		u := auth.User{
			Base:     demoBase(demoUser, i+1, s.now),
			Username: a.Username, Phone: ptr(a.Phone), PasswordHash: string(hash),
			FullName: a.FullName, Role: a.Role, Active: true,
		}
		if err := s.db.Create(&u).Error; err != nil {
			return err
		}
		if !a.Active {
			if err := s.deactivate(&auth.User{}, u.ID.String()); err != nil {
				return err
			}
		}
	}
	return s.db.Create(&notification.DeviceToken{
		UserID: demoID(demoUser, 1), Token: "demo-fcm-token-owner", Platform: "android", LastSeenAt: s.now,
	}).Error
}

var demoProducts = []struct {
	name         string
	category     int
	unit         int
	price        int64
	cost         int64
	step         string
	seasonal     bool
	discontinued bool
}{
	{"Rau muống", 1, 2, 10000, 4000, "1", false, false},
	{"Cải ngọt", 1, 1, 18000, 8000, "0.1", false, false},
	{"Xà lách", 1, 1, 30000, 14000, "0.1", false, false},
	{"Mồng tơi", 1, 2, 9000, 3500, "1", false, false},
	{"Cải thìa", 1, 1, 20000, 9000, "0.1", false, false},
	{"Hành lá", 2, 1, 35000, 18000, "0.1", false, false},
	{"Rau mùi", 2, 2, 5000, 2000, "1", false, false},
	{"Húng quế", 2, 2, 5000, 2000, "1", false, false},
	{"Cà chua", 3, 1, 25000, 12000, "0.1", false, false},
	{"Dưa leo", 3, 1, 17000, 8000, "0.1", false, false},
	{"Cà rốt", 3, 1, 22000, 11000, "0.1", true, false},
	{"Khoai lang", 3, 1, 19000, 9000, "0.5", false, false},
	{"Chuối sứ", 4, 1, 15000, 7000, "0.1", false, false},
	{"Đu đủ", 4, 1, 14000, 6000, "0.1", true, false},
	{"Rau rừng (ngừng bán)", 1, 3, 28000, 15000, "1", true, true},
}

var demoUnits = []struct{ name, slug string }{
	{"kg", "kg"}, {"bó", "bo"}, {"túi", "tui"}, {"cái", "cai"}, {"lít", "lit"},
}

func (s *demoSeeder) catalog() error {
	categories := []struct{ name, description string }{
		{"Rau ăn lá", "Rau thu hoạch lá, bán trong ngày"},
		{"Rau gia vị", "Hành, ngò, húng..."},
		{"Củ quả", "Cà chua, dưa leo, khoai..."},
		{"Trái cây", "Trái cây vườn nhà"},
		{"Hàng khô (ẩn)", "Danh mục đã tắt"},
	}
	for i, c := range categories {
		row := product.Category{Base: demoBase(demoCategory, i+1, s.now), Name: c.name, Description: c.description, Active: true}
		if err := s.db.Create(&row).Error; err != nil {
			return err
		}
	}
	if err := s.deactivate(&product.Category{}, demoID(demoCategory, len(categories))); err != nil {
		return err
	}
	for i, u := range demoUnits {
		row := product.Unit{Base: demoBase(demoUnit, i+1, s.now), Name: u.name, Slug: u.slug, Active: true}
		if err := s.db.Create(&row).Error; err != nil {
			return err
		}
	}

	for i, p := range demoProducts {
		id := demoID(demoProduct, i+1)
		row := product.Product{
			Base:       demoBase(demoProduct, i+1, s.now),
			CategoryID: ptr(demoID(demoCategory, p.category)), UnitID: ptr(demoID(demoUnit, p.unit)),
			Name: p.name, Unit: demoUnits[p.unit-1].name, Sensitivity: p.step,
			SellPrice: p.price, CostPrice: p.cost, CropType: p.name, Seasonal: p.seasonal, Active: true,
		}
		if i == 0 {
			row.ImageURL = s.fileURL(demoImageName)
		}
		if err := s.db.Create(&row).Error; err != nil {
			return err
		}
		if err := s.db.Create(&product.ProductCategory{
			ProductID: id, CategoryID: demoID(demoCategory, p.category),
		}).Error; err != nil {
			return err
		}
		if p.discontinued {
			if err := s.deactivate(&product.Product{}, id); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *demoSeeder) customers() error {
	// 5 and 6 are the same person, to try POST /customers/merge.
	rows := []struct{ code, name, phone, address, notes string }{
		{customer.WalkInCode, "Khách vãng lai", "", "", ""},
		{"CUS-0002", "Quán cơm Bà Bảy", "0912000002", "12 Lê Lợi, TP. Huế", "Lấy hàng trước 6h sáng"},
		{"CUS-0003", "Nhà hàng Sông Hương", "0912000003", "3 Lê Duẩn, TP. Huế", "Thanh toán cuối tháng"},
		{"CUS-0004", "Cô Hoa chợ Đông Ba", "0912000004", "Chợ Đông Ba", ""},
		{"CUS-0005", "Chị Lan", "0912000005", "", ""},
		{"CUS-0006", "C. Lan (trùng)", "", "45 Nguyễn Huệ, TP. Huế", ""},
		{"CUS-0007", "Bếp ăn trường Hoa Mai", "0912000007", "8 Trần Phú, TP. Huế", "Cần hoá đơn"},
		{"CUS-0008", "Anh Tuấn", "0912000008", "", "Khách mới, chưa mua lần nào"},
	}
	for i, c := range rows {
		row := customer.Customer{
			Base: demoBase(demoCustomer, i+1, s.now),
			Code: c.code, Name: c.name, Phone: c.phone, Address: c.address, Notes: c.notes,
			Active: true, IsWalkIn: c.code == customer.WalkInCode,
		}
		if err := s.db.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *demoSeeder) farm() error {
	plots := []crop.Plot{
		{Name: "Luống A", Location: "Phía đông, gần giếng", AreaSqM: 120, Description: "Đất thịt, có tưới nhỏ giọt"},
		{Name: "Luống B", Location: "Phía tây", AreaSqM: 80, Description: "Có lưới che"},
		{Name: "Nhà lưới C", Location: "Sau nhà", AreaSqM: 200, Description: "Trồng cà chua, dưa leo"},
	}
	for i := range plots {
		plots[i].Base = demoBase(demoPlot, i+1, s.now)
		plots[i].Status = crop.PlotActive
	}
	if err := s.db.Create(&plots).Error; err != nil {
		return err
	}

	batches := []struct {
		plot, product    int
		planted, harvest int // days from today
		status           crop.BatchStatus
		note             string
	}{
		{1, 1, -20, 5, crop.BatchGrowing, "Lứa rau muống thứ 3"},
		{3, 9, -80, -10, crop.BatchGrowing, "Cà chua bi giống Đà Lạt"},
		{2, 3, -30, 2, crop.BatchGrowing, "Xà lách thuỷ canh"},
		{2, 11, 3, 95, crop.BatchPlanned, "Chờ dọn luống"},
	}
	for i, b := range batches {
		row := crop.CropBatch{
			Base:   demoBase(demoBatch, i+1, s.now),
			PlotID: demoID(demoPlot, b.plot), ProductID: ptr(demoID(demoProduct, b.product)),
			CropName: demoProducts[b.product-1].name, PlantedAt: s.date(b.planted),
			ExpectedHarvest: ptr(s.date(b.harvest)), Status: b.status, Note: b.note,
		}
		if err := s.db.Create(&row).Error; err != nil {
			return err
		}
	}

	svc := crop.NewService(crop.NewRepository(s.db), inventory.NewService(inventory.NewRepository(s.db)))
	owner := demoID(demoUser, 1)
	activities := []struct {
		batch int
		req   crop.CreateActivityRequest
	}{
		{1, crop.CreateActivityRequest{Type: crop.ActivitySow, ActivityAt: s.day(-20), Note: "Gieo 200g hạt"}},
		{1, crop.CreateActivityRequest{Type: crop.ActivityFertilize, ActivityAt: s.day(-10), Note: "Bón phân hữu cơ"}},
		{1, crop.CreateActivityRequest{Type: crop.ActivityWater, ActivityAt: s.day(-1), Note: "Tưới sáng và chiều"}},
		{2, crop.CreateActivityRequest{Type: crop.ActivityPest, ActivityAt: s.day(-25), Note: "Bẫy ruồi vàng"}},
	}
	for _, a := range activities {
		if _, err := svc.AddActivity(demoID(demoBatch, a.batch), a.req, owner); err != nil {
			return err
		}
	}
	// Marks the batch harvested and adds 60 kg to stock.
	_, err := svc.RecordHarvest(demoID(demoBatch, 2), crop.CreateHarvestRequest{
		ProductID: demoID(demoProduct, 9), Quantity: 60, HarvestedAt: s.day(-9), Note: "Đợt 1",
	}, owner)
	return err
}

func (s *demoSeeder) stock() error {
	svc := inventory.NewService(inventory.NewRepository(s.db))
	for i := range demoProducts {
		qty := float64(30 + (i*17)%50)
		switch i + 1 {
		case 7:
			qty = 3 // low stock
		case 9:
			continue // stocked by the harvest
		}
		if _, err := svc.Adjust(inventory.AdjustmentRequest{
			ProductID: demoID(demoProduct, i+1), Quantity: qty, Note: "Tồn đầu kỳ",
		}, demoID(demoUser, 1)); err != nil {
			return err
		}
	}
	return nil
}

// Orders 1–5 have one status each, for the examples in the docs; the rest
// are completed sales over the last four weeks.
func (s *demoSeeder) orders() error {
	svc := order.NewService(order.NewRepository(s.db), product.NewRepository(s.db),
		inventory.NewService(inventory.NewRepository(s.db)))
	staff := demoID(demoUser, 2)
	item := func(p int, qty float64) order.OrderItemRequest {
		return order.OrderItemRequest{ProductID: demoID(demoProduct, p), Quantity: qty}
	}
	create := func(n int, at time.Time, req order.CreateOrderRequest) error {
		req.ID, req.CreatedAt = ptr(demoID(demoOrder, n)), &at
		_, err := svc.Create(req, staff)
		return err
	}
	// Minutes ago, but never before today: "today" always has these orders.
	midnight := time.Date(s.now.Year(), s.now.Month(), s.now.Day(), 0, 0, 0, 0, s.now.Location())
	ago := func(minutes int) time.Time {
		if t := s.now.Add(-time.Duration(minutes) * time.Minute); t.After(midnight) {
			return t
		}
		return midnight
	}

	named := []order.CreateOrderRequest{
		{
			CustomerID: ptr(demoID(demoCustomer, 2)), Status: order.StatusDraft, PaidAmount: ptr(int64(0)),
			Note: "Chờ khách xác nhận", Items: []order.OrderItemRequest{item(1, 10), item(6, 0.5)},
		},
		{
			CustomerID: ptr(demoID(demoCustomer, 3)), Status: order.StatusConfirmed, PaidAmount: ptr(int64(0)),
			FulfillmentType: order.FulfillmentDelivery, DeliveryAddress: "3 Lê Duẩn, TP. Huế",
			Items: []order.OrderItemRequest{item(3, 2.5), item(9, 4)},
		},
		{
			CustomerID: ptr(demoID(demoCustomer, 4)), Status: order.StatusDelivered, PaidAmount: ptr(int64(50000)),
			Discount: 5000, Items: []order.OrderItemRequest{item(2, 5), item(10, 6)},
		},
		{
			CustomerID: ptr(demoID(demoCustomer, 1)), Status: order.StatusDelivered,
			Items: []order.OrderItemRequest{item(13, 2)},
		},
		{
			CustomerID: ptr(demoID(demoCustomer, 7)), Status: order.StatusConfirmed, PaidAmount: ptr(int64(0)),
			FulfillmentType: order.FulfillmentDelivery, DeliveryAddress: "8 Trần Phú, TP. Huế",
			Items: []order.OrderItemRequest{item(12, 8), item(5, 3)},
		},
	}
	for i, req := range named {
		if err := create(i+1, ago(15*(i+1)), req); err != nil {
			return fmt.Errorf("order %d: %w", i+1, err)
		}
	}
	if _, err := svc.AddPayment(demoID(demoOrder, 3), order.CreatePaymentRequest{
		Amount: 20000, Method: order.PaymentBank, Note: "Chuyển khoản lần 1",
	}, staff); err != nil {
		return err
	}
	for n, status := range map[int]order.Status{4: order.StatusCancelled, 5: order.StatusPacked} {
		if _, err := svc.UpdateStatus(demoID(demoOrder, n), order.UpdateStatusRequest{Status: status}); err != nil {
			return err
		}
	}

	n, regular := len(named), 0
	for d := 0; d < 28; d++ {
		for k := 0; k < 2+d%2; k++ {
			n++
			at := midnight.AddDate(0, 0, -d).Add(time.Duration(6+3*k)*time.Hour + time.Duration((n*7)%60)*time.Minute)
			if d == 0 {
				at = ago(100 + 20*k)
			}
			// Customer 8 never buys; every third sale is a walk-in.
			cust := 1
			if n%3 != 0 {
				cust = 2 + regular%6
				regular++
			}
			req := order.CreateOrderRequest{
				CustomerID: ptr(demoID(demoCustomer, cust)), Status: order.StatusDelivered,
				// Counter sales do not touch stock, like POST /api/v1/orders.
				AllowBackorder: true,
				Items:          []order.OrderItemRequest{item(1+n%14, float64(1+n%4)), item(1+(n+5)%14, float64(2+n%3))},
			}
			if n%5 == 0 {
				req.Discount = 2000
			}
			if cust == 3 { // the restaurant pays at the end of the month
				req.PaidAmount = ptr(int64(20000))
			}
			if err := create(n, at, req); err != nil {
				return fmt.Errorf("order %d: %w", n, err)
			}
		}
	}
	return nil
}

func (s *demoSeeder) expenses() error {
	rows := []struct {
		category expense.Category
		amount   int64
		text     string
		day      int
	}{
		{expense.CategorySeed, 180000, "Hạt giống rau muống, cải ngọt", 0},
		{expense.CategoryFertilizer, 350000, "Phân hữu cơ 50kg", -2},
		{expense.CategoryFuel, 90000, "Xăng máy bơm", -4},
		{expense.CategoryLabor, 500000, "Thuê người dọn luống", -7},
		{expense.CategoryOther, 120000, "Túi đựng, dây buộc", -10},
		{expense.CategoryFuel, 85000, "Xăng giao hàng", -16},
		{expense.CategorySeed, 240000, "Cây giống cà chua", -24},
		{expense.CategoryLabor, 600000, "Công thu hoạch cà chua", -33},
	}
	for i, e := range rows {
		row := expense.Expense{
			Base: demoBase(demoExpense, i+1, s.now), Category: e.category, Amount: e.amount,
			Description: e.text, ExpenseDate: s.date(e.day), CreatedBy: demoID(demoUser, 1),
		}
		if err := s.db.Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *demoSeeder) planting() error {
	rows := []planting.PlantingSchedule{
		{ // still in spray quarantine
			VegetableName: "Rau muống", SeedType: "Hạt lá tre", PlantingDate: s.day(-22), ExpectedHarvestDate: s.day(3),
			Area: "120", SeedQuantity: "200", SeedUnit: "g", Location: "Luống A", ExpectedYield: "80", SeedCost: "60000",
			Notes: "Lứa thứ 3 trong năm",
			SprayTasks: []planting.SprayTask{{
				SprayDate: s.day(-5), PesticideName: "Neem Oil", PesticideType: "Sinh học",
				Dosage: "20ml/16l", QuarantineDate: s.day(2), QuarantineDays: ptr(7), Cost: "45000", Description: "Trị sâu ăn lá",
			}},
			FertilizeTasks: []planting.FertilizeTask{{
				FertilizeDate: s.day(-10), FertilizerName: "Phân trùn quế",
				FertilizerType: "Hữu cơ", Amount: "15", Unit: "kg", ApplicationMethod: "Rải gốc", ApplicationNumber: ptr(1), Cost: "90000",
			}},
			PlantingTasks: []planting.PlantingTask{{TaskName: "Nhổ cỏ", TaskDate: s.day(0), TaskType: "Chăm sóc"}},
		},
		{ // work due today
			VegetableName: "Xà lách", SeedType: "Xà lách Lô Lô", PlantingDate: s.day(-30), ExpectedHarvestDate: s.day(0),
			Area: "80", SeedQuantity: "500", SeedUnit: "cây", Location: "Luống B", ExpectedYield: "60", SeedCost: "150000",
			FertilizeTasks: []planting.FertilizeTask{{
				FertilizeDate: s.day(0), FertilizerName: "Phân cá", Amount: "2", Unit: "lít",
				ApplicationMethod: "Pha tưới", ApplicationNumber: ptr(2), Cost: "70000",
			}},
		},
		{ // overdue
			VegetableName: "Dưa leo", SeedType: "F1", PlantingDate: s.day(-45), ExpectedHarvestDate: s.day(-1),
			Area: "100", Location: "Nhà lưới C", ExpectedYield: "150", SeedCost: "200000",
		},
		{ // harvested
			VegetableName: "Cải ngọt", PlantingDate: s.day(-60), ExpectedHarvestDate: s.day(-28), ActualHarvestDate: s.day(-27),
			Area: "60", Location: "Luống B", ExpectedYield: "50", ActualYield: "46.5", SeedCost: "40000",
			Status: 1, IsHarvested: true,
			PlantingTasks: []planting.PlantingTask{{TaskName: "Tỉa thưa", TaskDate: s.day(-45), TaskType: "Chăm sóc", Status: 1}},
		},
	}
	for i := range rows {
		rows[i].Base = demoBase(demoPlanting, i+1, s.now.Add(-time.Duration(i)*time.Minute))
		if err := s.db.Create(&rows[i]).Error; err != nil {
			return err
		}
	}
	// The reminders the scheduler would send today.
	for _, n := range notification.DueReminders(rows, s.now) {
		if err := s.db.Create(&n).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *demoSeeder) feedback() error {
	return s.db.Create(&[]feedback.Feedback{
		{Content: "Ứng dụng dễ dùng, tính tiền nhanh.", Rating: ptr(5), FullName: "Nguyễn Văn Chủ", UserID: ptr(demoID(demoUser, 1)), AppVersion: "2.0.4+9 (Android)"},
		{Content: "Mong có thêm in hoá đơn qua bluetooth.", Rating: ptr(4), FullName: "Trần Thị Nhân Viên", UserID: ptr(demoID(demoUser, 2))},
	}).Error
}

const (
	demoImageName = "demo-rau-muong.png"
	demoAPKName   = "demo.apk"
)

func (s *demoSeeder) fileURL(name string) string {
	return s.cfg.Media.PublicBaseURL + "/uploads/" + name
}

// files writes a sample picture and a placeholder Android release, so /media
// and /app/version answer too. Files already there are left alone.
func (s *demoSeeder) files() error {
	dir := s.cfg.Media.UploadDir
	apkDir := filepath.Join(dir, "apk")
	if err := os.MkdirAll(apkDir, 0o755); err != nil {
		return err
	}
	img := image.NewRGBA(image.Rect(0, 0, 320, 320))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{0x2E, 0x7D, 0x32, 0xFF}}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(100, 60, 220, 260), &image.Uniform{C: color.RGBA{0xA5, 0xD6, 0xA7, 0xFF}}, image.Point{}, draw.Src)
	if err := writeNew(filepath.Join(dir, demoImageName), func(f *os.File) error { return png.Encode(f, img) }); err != nil {
		return err
	}
	apk := []byte("demo placeholder, not an installable APK\n")
	if err := writeNew(filepath.Join(apkDir, demoAPKName), func(f *os.File) error {
		_, err := f.Write(apk)
		return err
	}); err != nil {
		return err
	}
	if err := writeNew(filepath.Join(apkDir, "latest.json"), func(f *os.File) error {
		// Build 1: no installed app sees it as an update.
		return json.NewEncoder(f).Encode(map[string]any{
			"version": "1.0.0", "build": 1, "file": demoAPKName, "notes": "Bản phát hành mẫu",
			"min_build": 0, "size": len(apk),
			"sha256":      "0000000000000000000000000000000000000000000000000000000000000000",
			"released_at": s.now.Format(time.RFC3339),
		})
	}); err != nil {
		return err
	}
	info, err := os.Stat(filepath.Join(dir, demoImageName))
	if err != nil {
		return err
	}
	return s.db.Create(&media.Media{
		Base: demoBase(demoMedia, 1, s.now), FileURL: s.fileURL(demoImageName), FileName: "rau-muong.png",
		FilePath: "uploads/" + demoImageName, FileSize: info.Size(), MimeType: "image/png",
		EntityType: "product", EntityID: ptr(demoID(demoProduct, 1)),
	}).Error
}

func writeNew(path string, write func(*os.File) error) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := write(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
