package settings_test

import (
	"errors"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"tinh-tien-api/internal/domain/settings"
)

func newService(t *testing.T) *settings.Service {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&settings.Setting{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return settings.NewService(settings.NewRepository(db))
}

func ptr[T any](v T) *T { return &v }

func TestUpdateShopSettings(t *testing.T) {
	svc := newService(t)
	got, err := svc.UpdateShopSettings(settings.UpdateSettingsRequest{Name: ptr("  Vườn Rau "), Phone: ptr("0234 3823 456")})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	want := settings.ShopSettings{Name: "Vườn Rau", Phone: "0234 3823 456", Currency: "VND"}
	if *got != want {
		t.Fatalf("settings = %+v, want %+v", *got, want)
	}

	for name, tt := range map[string]struct {
		req  settings.UpdateSettingsRequest
		want error
	}{
		"blank name":   {settings.UpdateSettingsRequest{Name: ptr(" ")}, settings.ErrInvalidName},
		"long name":    {settings.UpdateSettingsRequest{Name: ptr(string(make([]rune, 121)))}, settings.ErrInvalidName},
		"bad phone":    {settings.UpdateSettingsRequest{Name: ptr("Khác"), Phone: ptr("abc")}, settings.ErrInvalidPhone},
		"bad currency": {settings.UpdateSettingsRequest{Name: ptr("Khác"), Currency: ptr("đồng")}, settings.ErrInvalidCurrency},
	} {
		if _, err := svc.UpdateShopSettings(tt.req); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tt.want)
		}
	}
	if got, _ = svc.GetShopSettingsDisplay(); *got != want {
		t.Errorf("a refused update changed the settings: %+v", *got)
	}

	if got, err = svc.UpdateShopSettings(settings.UpdateSettingsRequest{Phone: ptr("")}); err != nil || got.Phone != "" || got.Name != want.Name {
		t.Errorf("clear phone: %+v, %v", got, err)
	}
}
