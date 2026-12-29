package product_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"tinh-tien-api/internal/domain/product"
)

type fixture struct {
	svc        *product.Service
	kg, bunch  product.Unit
	leaf, root product.Category
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1) // every connection to :memory: is its own database
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&product.Category{}, &product.Unit{}, &product.Product{},
		&product.ProductCategory{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	f := fixture{
		svc:   product.NewService(product.NewRepository(db)),
		kg:    product.Unit{Name: "kg", Active: true},
		bunch: product.Unit{Name: "bó", Active: true},
		leaf:  product.Category{Name: "Rau lá", Active: true},
		root:  product.Category{Name: "Củ quả", Active: true},
	}
	for _, row := range []any{&f.kg, &f.bunch, &f.leaf, &f.root} {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	return f
}

func ptr[T any](v T) *T { return &v }

// newProduct creates a product sold by kg in category leaf.
func (f fixture) newProduct(t *testing.T) string {
	t.Helper()
	p, err := f.svc.CreateProduct(product.CreateProductRequest{
		Name: "Rau muống", Unit: "kg", SellPrice: 10000,
		UnitID: ptr(f.kg.ID.String()), CategoryID: ptr(f.leaf.ID.String()),
	})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	return p.ID.String()
}

func (f fixture) reload(t *testing.T, id string) *product.Product {
	t.Helper()
	p, err := f.svc.GetProduct(id)
	if err != nil {
		t.Fatalf("get product: %v", err)
	}
	return p
}

func str(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

func TestUpdateProductSavesUnitAndCategory(t *testing.T) {
	f := newFixture(t)
	id := f.newProduct(t)
	unitID, catID := f.bunch.ID.String(), f.root.ID.String()

	got, err := f.svc.UpdateProduct(id, product.UpdateProductRequest{UnitID: &unitID, CategoryID: &catID})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	// Both the returned product and the stored one must show the new values.
	for name, p := range map[string]*product.Product{"returned": got, "stored": f.reload(t, id)} {
		if str(p.UnitID) != unitID || p.UnitRef == nil || p.UnitRef.Name != "bó" {
			t.Errorf("%s: unit_id = %s, unit_ref = %+v, want bó", name, str(p.UnitID), p.UnitRef)
		}
		if p.Unit != "bó" {
			t.Errorf("%s: unit = %q, want the new unit's name", name, p.Unit)
		}
		if str(p.CategoryID) != catID || p.Category == nil || p.Category.Name != "Củ quả" {
			t.Errorf("%s: category_id = %s, category = %+v, want Củ quả", name, str(p.CategoryID), p.Category)
		}
		if p.Name != "Rau muống" || p.SellPrice != 10000 {
			t.Errorf("%s: other fields changed: %q %d", name, p.Name, p.SellPrice)
		}
	}
}

func TestUpdateProductKeepsUnitAndCategoryWhenNotSent(t *testing.T) {
	f := newFixture(t)
	id := f.newProduct(t)
	if _, err := f.svc.UpdateProduct(id, product.UpdateProductRequest{SellPrice: ptr(int64(12000))}); err != nil {
		t.Fatalf("update: %v", err)
	}
	p := f.reload(t, id)
	if str(p.UnitID) != f.kg.ID.String() || str(p.CategoryID) != f.leaf.ID.String() || p.SellPrice != 12000 {
		t.Errorf("unit %s, category %s, price %d", str(p.UnitID), str(p.CategoryID), p.SellPrice)
	}
}

func TestUpdateProductEmptyIDClears(t *testing.T) {
	f := newFixture(t)
	id := f.newProduct(t)
	if _, err := f.svc.UpdateProduct(id, product.UpdateProductRequest{UnitID: ptr(""), CategoryID: ptr("")}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if p := f.reload(t, id); p.UnitID != nil || p.CategoryID != nil {
		t.Errorf("unit %s, category %s, want both cleared", str(p.UnitID), str(p.CategoryID))
	}
}

func TestProductCategoryIDWithCategoryIDs(t *testing.T) {
	f := newFixture(t)
	leaf, root := f.leaf.ID.String(), f.root.ID.String()

	created, err := f.svc.CreateProduct(product.CreateProductRequest{
		Name: "Cà rốt", CategoryID: &leaf, CategoryIDs: []string{leaf},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id := created.ID.String()
	if p := f.reload(t, id); str(p.CategoryID) != leaf || len(p.Categories) != 1 {
		t.Errorf("after create: category_id %s, categories %v", str(p.CategoryID), p.Categories)
	}

	if _, err := f.svc.UpdateProduct(id, product.UpdateProductRequest{
		CategoryID: &root, CategoryIDs: []string{leaf, root},
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	if p := f.reload(t, id); str(p.CategoryID) != root || len(p.Categories) != 2 {
		t.Errorf("after update: category_id %s, categories %v", str(p.CategoryID), p.Categories)
	}

	// The app only knows category_ids: a category it removes must not come
	// back through the old category_id column.
	if _, err := f.svc.UpdateProduct(id, product.UpdateProductRequest{CategoryIDs: []string{}}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if p := f.reload(t, id); p.CategoryID != nil || len(p.Categories) != 0 {
		t.Errorf("after clear: category_id %s, categories %v", str(p.CategoryID), p.Categories)
	}
}

func TestProductRejectsUnknownUnitAndCategory(t *testing.T) {
	f := newFixture(t)
	id := f.newProduct(t)
	for _, bad := range []string{"not-a-uuid", uuid.NewString()} {
		cases := map[string]error{}
		_, cases["create unit"] = f.svc.CreateProduct(product.CreateProductRequest{Name: "A", UnitID: ptr(bad)})
		_, cases["create category"] = f.svc.CreateProduct(product.CreateProductRequest{Name: "A", CategoryID: ptr(bad)})
		_, cases["update unit"] = f.svc.UpdateProduct(id, product.UpdateProductRequest{UnitID: ptr(bad)})
		_, cases["update category"] = f.svc.UpdateProduct(id, product.UpdateProductRequest{CategoryID: ptr(bad)})
		for name, err := range cases {
			var invalid *product.ValidationError
			if !errors.As(err, &invalid) {
				t.Errorf("%s %q: err = %v, want ValidationError", name, bad, err)
			}
		}
	}
	if p := f.reload(t, id); str(p.UnitID) != f.kg.ID.String() || str(p.CategoryID) != f.leaf.ID.String() {
		t.Errorf("rejected update changed the product: unit %s, category %s", str(p.UnitID), str(p.CategoryID))
	}
}

func TestCreateKeepsActive(t *testing.T) {
	f := newFixture(t)
	cases := []struct {
		name   string
		active *bool
		want   bool
	}{{"off", ptr(false), false}, {"on", ptr(true), true}, {"not sent", nil, true}}
	for _, c := range cases {
		p, err := f.svc.CreateProduct(product.CreateProductRequest{Name: c.name, Active: c.active})
		if err != nil {
			t.Fatalf("%s: create product: %v", c.name, err)
		}
		if stored := f.reload(t, p.ID.String()); p.Active != c.want || stored.Active != c.want {
			t.Errorf("product %s: returned %v, stored %v, want %v", c.name, p.Active, stored.Active, c.want)
		}

		cat, err := f.svc.CreateCategory(product.CreateCategoryRequest{Name: c.name, Active: c.active})
		if err != nil {
			t.Fatalf("%s: create category: %v", c.name, err)
		}
		stored, err := f.svc.GetCategory(cat.ID.String())
		if err != nil {
			t.Fatalf("%s: get category: %v", c.name, err)
		}
		if cat.Active != c.want || stored.Active != c.want {
			t.Errorf("category %s: returned %v, stored %v, want %v", c.name, cat.Active, stored.Active, c.want)
		}
	}
	for status, want := range map[int]bool{0: false, 1: true} {
		u, err := f.svc.CreateUnit(map[int]string{0: "khay", 1: "túi"}[status], "", status)
		if err != nil {
			t.Fatalf("create unit: %v", err)
		}
		stored, err := f.svc.GetUnit(u.ID.String())
		if err != nil {
			t.Fatalf("get unit: %v", err)
		}
		if u.Active != want || stored.Active != want {
			t.Errorf("unit status %d: returned %v, stored %v, want %v", status, u.Active, stored.Active, want)
		}
	}
}

func TestCategoryInput(t *testing.T) {
	f := newFixture(t)
	var invalid *product.ValidationError
	if _, err := f.svc.CreateCategory(product.CreateCategoryRequest{Name: " "}); !errors.As(err, &invalid) {
		t.Errorf("create blank: err = %v, want ValidationError", err)
	}
	id := f.leaf.ID.String()
	if _, err := f.svc.UpdateCategory(id, product.UpdateCategoryRequest{Name: ptr("")}); !errors.As(err, &invalid) {
		t.Errorf("update blank: err = %v, want ValidationError", err)
	}
	if err := f.svc.DeleteCategory(id); err != nil {
		t.Errorf("delete: %v", err)
	}
	if err := f.svc.DeleteCategory(id); !errors.Is(err, product.ErrNotFound) {
		t.Errorf("delete again: err = %v, want ErrNotFound", err)
	}
}

func TestUnitNameRequired(t *testing.T) {
	f := newFixture(t)
	var invalid *product.ValidationError
	if _, err := f.svc.CreateUnit("  ", "", 1); !errors.As(err, &invalid) {
		t.Errorf("create blank: err = %v, want ValidationError", err)
	}
	if _, err := f.svc.UpdateUnit(f.kg.ID.String(), ptr(""), nil, nil); !errors.As(err, &invalid) {
		t.Errorf("update blank: err = %v, want ValidationError", err)
	}
}

// Products keep a copy of the unit name, so renaming the unit must reach them.
func TestRenameUnitRenamesItOnProducts(t *testing.T) {
	f := newFixture(t)
	id := f.newProduct(t)
	other, err := f.svc.CreateProduct(product.CreateProductRequest{
		Name: "Hành lá", Unit: "bó", SellPrice: 5000, UnitID: ptr(f.bunch.ID.String()),
	})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	if _, err := f.svc.UpdateUnit(f.kg.ID.String(), ptr("kilôgam"), nil, nil); err != nil {
		t.Fatalf("rename unit: %v", err)
	}
	if got := f.reload(t, id).Unit; got != "kilôgam" {
		t.Errorf("product unit = %q, want kilôgam", got)
	}
	if got := f.reload(t, other.ID.String()).Unit; got != "bó" {
		t.Errorf("other product unit = %q, want bó", got)
	}
}
