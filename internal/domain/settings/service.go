package settings

import (
	"errors"
	"regexp"
	"strings"
)

var (
	ErrInvalidName     = errors.New("shop name must have 1 to 120 characters")
	ErrInvalidPhone    = errors.New("invalid shop phone")
	ErrInvalidCurrency = errors.New("currency must be a 3-letter code")
)

const maxNameLength = 120

var (
	// Loose on purpose: landlines and hotlines are fine too.
	phonePattern    = regexp.MustCompile(`^\+?[0-9][0-9 .()-]{5,30}$`)
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
)

type Service struct {
	repo *Repository
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) GetShopSettings() (*ShopSettings, error) {
	name, err := s.repo.Get(KeyShopName)
	if err != nil {
		return nil, err
	}
	phone, err := s.repo.Get(KeyShopPhone)
	if err != nil {
		return nil, err
	}
	currency, err := s.repo.Get(KeyCurrency)
	if err != nil {
		return nil, err
	}
	return &ShopSettings{Name: name, Phone: phone, Currency: currency}, nil
}

func (s *Service) GetShopSettingsDisplay() (*ShopSettings, error) {
	shop, err := s.GetShopSettings()
	if err != nil {
		return nil, err
	}
	if shop.Currency == "" {
		shop.Currency = "VND"
	}
	return shop, nil
}

func (s *Service) UpdateShopSettings(req UpdateSettingsRequest) (*ShopSettings, error) {
	values, err := req.clean()
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetAll(values); err != nil {
		return nil, err
	}
	return s.GetShopSettingsDisplay()
}

func (s *Service) SeedDefaults(name, phone, currency string) error {
	if name != "" {
		v, err := s.repo.Get(KeyShopName)
		if err != nil {
			return err
		}
		if v == "" {
			if err := s.repo.Set(KeyShopName, name); err != nil {
				return err
			}
		}
	}
	if phone != "" {
		v, err := s.repo.Get(KeyShopPhone)
		if err != nil {
			return err
		}
		if v == "" {
			if err := s.repo.Set(KeyShopPhone, phone); err != nil {
				return err
			}
		}
	}
	v, err := s.repo.Get(KeyCurrency)
	if err != nil {
		return err
	}
	if v == "" {
		if currency == "" {
			currency = "VND"
		}
		if err := s.repo.Set(KeyCurrency, currency); err != nil {
			return err
		}
	}
	return nil
}

// clean trims what was typed and checks it. nil fields stay nil (unchanged).
func (req UpdateSettingsRequest) clean() (map[string]string, error) {
	values := map[string]string{}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || len([]rune(name)) > maxNameLength {
			return nil, ErrInvalidName
		}
		values[KeyShopName] = name
	}
	if req.Phone != nil {
		phone := strings.TrimSpace(*req.Phone)
		if phone != "" && !phonePattern.MatchString(phone) {
			return nil, ErrInvalidPhone
		}
		values[KeyShopPhone] = phone
	}
	if req.Currency != nil {
		currency := strings.ToUpper(strings.TrimSpace(*req.Currency))
		if !currencyPattern.MatchString(currency) {
			return nil, ErrInvalidCurrency
		}
		values[KeyCurrency] = currency
	}
	return values, nil
}
