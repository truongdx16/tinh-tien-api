package mobile

import (
	"errors"
	"net/http"

	"tinh-tien-api/internal/domain/apprelease"
	"tinh-tien-api/internal/mobile/adapter"
)

// AppVersionMobileHandler tells the Android app which APK is the latest,
// for in-app updates (the user downloads and installs it themselves).
type AppVersionMobileHandler struct {
	svc *apprelease.Service
}

func NewAppVersionMobileHandler(svc *apprelease.Service) *AppVersionMobileHandler {
	return &AppVersionMobileHandler{svc: svc}
}

// Latest: GET /app/version (public: the login screen checks too).
func (h *AppVersionMobileHandler) Latest(w http.ResponseWriter, _ *http.Request) {
	// Always the latest answer (a new release must show at once).
	w.Header().Set("Cache-Control", "no-store")
	release, err := h.svc.Offered()
	switch {
	case errors.Is(err, apprelease.ErrNoRelease):
		adapter.Fail(w, http.StatusNotFound, "Chưa có bản cập nhật")
	case errors.Is(err, apprelease.ErrInvalidManifest):
		adapter.Fail(w, http.StatusInternalServerError, "Thông tin phiên bản không hợp lệ")
	case err != nil:
		adapter.Fail(w, http.StatusInternalServerError, "Không đọc được thông tin phiên bản")
	default:
		adapter.OK(w, "latest app version", release)
	}
}
