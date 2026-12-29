package mobile

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"tinh-tien-api/internal/domain/customer"
	"tinh-tien-api/internal/mobile/adapter"
	"tinh-tien-api/internal/pkg/httputil"
)

type MobileCustomerDto struct {
	ID       string  `json:"id"`
	Code     *string `json:"code"`
	Name     string  `json:"name"`
	Phone    *string `json:"phone"`
	Address  *string `json:"address"`
	Status   int     `json:"status"`
	IsWalkIn bool    `json:"is_walk_in"`
}

type CustomerMobileHandler struct {
	svc *customer.Service
}

func NewCustomerMobileHandler(svc *customer.Service) *CustomerMobileHandler {
	return &CustomerMobileHandler{svc: svc}
}

func (h *CustomerMobileHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page := 1
	perPage := 20
	if p := q.Get("per_page"); p != "" {
		if v, err := strconv.Atoi(p); err == nil && v > 0 {
			perPage = v
		}
	}
	if p := q.Get("page"); p != "" {
		if v, err := strconv.Atoi(p); err == nil && v > 0 {
			page = v
		}
	}
	listQ := customer.ListQuery{Search: q.Get("search"), Page: page, PageSize: perPage}
	items, total, err := h.svc.List(listQ)
	if err != nil {
		adapter.Fail(w, http.StatusInternalServerError, "Không tải được danh sách khách hàng")
		return
	}
	dtos := make([]MobileCustomerDto, 0, len(items))
	for _, c := range items {
		dtos = append(dtos, toCustomerDto(c))
	}
	adapter.OKPaginated(w, "customers retrieved", dtos, page, total, perPage)
}

func (h *CustomerMobileHandler) Create(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code     *string `json:"code"`
		Name     string  `json:"name"`
		Phone    *string `json:"phone"`
		Address  *string `json:"address"`
		Status   int     `json:"status"`
		IsWalkIn bool    `json:"is_walk_in"`
	}
	if err := httputil.Decode(r, &body); err != nil {
		adapter.Fail(w, http.StatusBadRequest, "Dữ liệu gửi lên không hợp lệ")
		return
	}
	code := ""
	if body.Code != nil {
		code = *body.Code
	}
	phone := ""
	if body.Phone != nil {
		phone = *body.Phone
	}
	address := ""
	if body.Address != nil {
		address = *body.Address
	}
	c, err := h.svc.Create(customer.CreateCustomerRequest{
		Code:     code,
		Name:     body.Name,
		Phone:    phone,
		Address:  address,
		IsWalkIn: body.IsWalkIn,
	})
	if err != nil {
		adapter.Fail(w, http.StatusBadRequest, userMessage(err, "Không tạo được khách hàng"))
		return
	}
	adapter.Created(w, "customer created", toCustomerDto(*c))
}

func (h *CustomerMobileHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := h.svc.ResolveID(chi.URLParam(r, "id"))
	if err != nil {
		adapter.Fail(w, http.StatusNotFound, "Không tìm thấy khách hàng")
		return
	}
	var body struct {
		Code     *string `json:"code"`
		Name     *string `json:"name"`
		Phone    *string `json:"phone"`
		Address  *string `json:"address"`
		Status   *int    `json:"status"`
		IsWalkIn *bool   `json:"is_walk_in"`
	}
	if err := httputil.Decode(r, &body); err != nil {
		adapter.Fail(w, http.StatusBadRequest, "Dữ liệu gửi lên không hợp lệ")
		return
	}
	var c *customer.Customer
	var active *bool
	if body.Status != nil {
		a := *body.Status == 1
		active = &a
	}
	c, err = h.svc.Update(id, customer.UpdateCustomerRequest{
		Code:     body.Code,
		Name:     body.Name,
		Phone:    body.Phone,
		Address:  body.Address,
		Active:   active,
		IsWalkIn: body.IsWalkIn,
	})
	if err != nil {
		if errors.Is(err, customer.ErrNotFound) {
			adapter.Fail(w, http.StatusNotFound, "Không tìm thấy khách hàng")
			return
		}
		if errors.Is(err, customer.ErrNameRequired) {
			adapter.Fail(w, http.StatusBadRequest, userMessage(err, ""))
			return
		}
		adapter.Fail(w, http.StatusInternalServerError, "Không cập nhật được khách hàng")
		return
	}
	adapter.OK(w, "customer updated", toCustomerDto(*c))
}

// Delete soft-deletes a customer. Their orders stay (history and statistics
// keep the name); the walk-in customer cannot be deleted.
func (h *CustomerMobileHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := h.svc.ResolveID(chi.URLParam(r, "id"))
	if err != nil {
		adapter.Fail(w, http.StatusNotFound, "Không tìm thấy khách hàng")
		return
	}
	if err := h.svc.Delete(id); err != nil {
		switch {
		case errors.Is(err, customer.ErrNotFound):
			adapter.Fail(w, http.StatusNotFound, "Không tìm thấy khách hàng")
		case errors.Is(err, customer.ErrWalkInProtected):
			adapter.Fail(w, http.StatusConflict, "Không thể xoá khách vãng lai")
		default:
			adapter.Fail(w, http.StatusInternalServerError, "Không xoá được khách hàng")
		}
		return
	}
	adapter.OK(w, "customer deleted", nil)
}

// Merge folds duplicate customers (same person, spelled differently) into one:
// their orders move to target_id and the duplicates are soft-deleted.
func (h *CustomerMobileHandler) Merge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TargetID  string   `json:"target_id"`
		SourceIDs []string `json:"source_ids"`
	}
	if err := httputil.Decode(r, &body); err != nil {
		adapter.Fail(w, http.StatusBadRequest, "Dữ liệu không hợp lệ")
		return
	}
	target, err := h.svc.ResolveID(body.TargetID)
	if err != nil {
		adapter.Fail(w, http.StatusNotFound, "Không tìm thấy khách hàng")
		return
	}
	sources := make([]string, 0, len(body.SourceIDs))
	for _, raw := range body.SourceIDs {
		id, err := h.svc.ResolveID(raw)
		if err != nil {
			adapter.Fail(w, http.StatusNotFound, "Không tìm thấy khách hàng")
			return
		}
		sources = append(sources, id)
	}
	moved, err := h.svc.Merge(target, sources)
	if err != nil {
		switch {
		case errors.Is(err, customer.ErrNotFound):
			adapter.Fail(w, http.StatusNotFound, "Không tìm thấy khách hàng")
		case errors.Is(err, customer.ErrInvalidMerge):
			adapter.Fail(w, http.StatusBadRequest, "Không thể gộp các khách hàng này")
		default:
			adapter.Fail(w, http.StatusInternalServerError, "Không gộp được khách hàng")
		}
		return
	}
	adapter.OK(w, "customers merged", map[string]int64{"moved_orders": moved})
}

// mobileCustomerID returns the id exposed to Flutter: the walk-in customer is
// always "CUS-0001" (the app compares Customer.id against that constant).
func mobileCustomerID(c customer.Customer) string {
	if c.IsWalkIn && c.Code == customer.WalkInCode {
		return customer.WalkInCode
	}
	return c.ID.String()
}

func toCustomerDto(c customer.Customer) MobileCustomerDto {
	var code, phone, address *string
	if c.Code != "" {
		code = &c.Code
	}
	if c.Phone != "" {
		phone = &c.Phone
	}
	if c.Address != "" {
		address = &c.Address
	}
	return MobileCustomerDto{
		ID:       mobileCustomerID(c),
		Code:     code,
		Name:     c.Name,
		Phone:    phone,
		Address:  address,
		Status:   adapter.BoolToStatus(c.Active),
		IsWalkIn: c.IsWalkIn,
	}
}
