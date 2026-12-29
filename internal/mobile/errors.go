package mobile

import (
	"errors"

	"tinh-tien-api/internal/domain/customer"
	"tinh-tien-api/internal/domain/inventory"
	"tinh-tien-api/internal/domain/order"
	"tinh-tien-api/internal/domain/planting"
	"tinh-tien-api/internal/domain/product"
	"tinh-tien-api/internal/mobile/adapter"
)

// The Flutter app shows `message` from the response as-is, so every error
// returned to it must be a user-facing Vietnamese sentence. userMessage maps
// known domain errors; anything else gets the fallback (never err.Error(),
// which would leak internal details in English).
var domainMessages = []struct {
	err error
	msg string
}{
	{order.ErrEmptyItems, "Đơn hàng phải có ít nhất 1 sản phẩm"},
	{order.ErrInvalidStatus, "Không thể chuyển đơn hàng sang trạng thái này"},
	{order.ErrOrderClosed, "Đơn hàng đã hoàn thành hoặc đã huỷ, không thể sửa"},
	{order.ErrPaymentExceedsTotal, "Số tiền thanh toán vượt quá số tiền còn nợ"},
	{order.ErrInvalidAmount, "Số tiền phải lớn hơn 0"},
	{order.ErrInvalidMethod, "Hình thức thanh toán không hợp lệ"},
	{order.ErrInvalidItem, "Số lượng phải lớn hơn 0"},
	{order.ErrNotFound, "Không tìm thấy đơn hàng"},
	{order.ErrInvalidClientID, "Mã đơn hàng không hợp lệ"},
	{order.ErrInvalidPaymentID, "Mã khoản thu không hợp lệ"},
	{order.ErrInvalidCreatedAt, "Ngày bán của đơn không hợp lệ (quá cũ hoặc ở tương lai)"},
	{product.ErrNotFound, "Không tìm thấy sản phẩm"},
	{customer.ErrNotFound, "Không tìm thấy khách hàng"},
	{customer.ErrNameRequired, "Vui lòng nhập tên khách hàng"},
	{inventory.ErrInsufficient, "Không đủ hàng trong kho"},
	{planting.ErrNotFound, "Không tìm thấy lịch gieo trồng"},
	{planting.ErrVegetableNameRequired, "Vui lòng nhập tên giống cây"},
	{adapter.ErrInvalidDate, "Ngày không hợp lệ (định dạng YYYY-MM-DD)"},
}

func userMessage(err error, fallback string) string {
	for _, m := range domainMessages {
		if errors.Is(err, m.err) {
			return m.msg
		}
	}
	var invalid *product.ValidationError
	if errors.As(err, &invalid) {
		return invalid.Msg
	}
	return fallback
}
