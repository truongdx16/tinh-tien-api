package apprelease

import (
	"errors"
	"net/http"

	"tinh-tien-api/internal/pkg/httputil"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Get: GET /v1/app-release
func (h *Handler) Get(w http.ResponseWriter, _ *http.Request) {
	st, err := h.svc.Status()
	if err != nil {
		httputil.Fail(w, http.StatusInternalServerError, "failed to get app release", err.Error())
		return
	}
	httputil.OK(w, "app release retrieved", st)
}

// Update: PUT /v1/app-release
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	var req UpdateRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.Fail(w, http.StatusBadRequest, "invalid request body", err.Error())
		return
	}
	st, err := h.svc.Update(req)
	if err != nil {
		code := http.StatusInternalServerError
		switch {
		case errors.Is(err, ErrInvalidMinBuild), errors.Is(err, ErrNotesTooLong):
			code = http.StatusBadRequest
		case errors.Is(err, ErrNoRelease):
			code = http.StatusNotFound
		case errors.Is(err, ErrReleaseChanged):
			code = http.StatusConflict
		}
		httputil.Fail(w, code, "failed to update app release", err.Error())
		return
	}
	httputil.OK(w, "app release updated", st)
}
