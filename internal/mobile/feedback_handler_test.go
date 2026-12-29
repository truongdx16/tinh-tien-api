package mobile

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"tinh-tien-api/internal/domain/auth"
	"tinh-tien-api/internal/domain/feedback"
)

// Feedback keeps the version of the app it was written in, from User-Agent.
func TestFeedbackKeepsAppVersion(t *testing.T) {
	db := openTestDB(t, &feedback.Feedback{})
	h := NewFeedbackMobileHandler(feedback.NewService(feedback.NewRepository(db)))
	for agent, want := range map[string]string{
		"TinhTien/2.0.4+9 (Android)":                      "2.0.4+9 (Android)",
		"TinhTien/2.1.0+12 (iOS)":                         "2.1.0+12 (iOS)",
		"Dart/3.9 (dart:io)":                              "",
		"Mozilla/5.0 (Macintosh) Safari/605.1.15":         "",
		"TinhTien/2.0.4+9 (Android) <script>":             "",
		"TinhTien/" + strings.Repeat("9", 200) + " (iOS)": "",
	} {
		req := asUser(httptest.NewRequest(http.MethodPost, "/feedback", strings.NewReader(`{"content":"Không in được"}`)),
			uuid.NewString(), auth.RoleStaff)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", agent)
		w := httptest.NewRecorder()
		h.Create(w, req)
		var body struct {
			Data MobileFeedbackDto `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusCreated {
			t.Fatalf("%q: %d %s", agent, w.Code, w.Body)
		}
		got := ""
		if body.Data.AppVersion != nil {
			got = *body.Data.AppVersion
		}
		var saved feedback.Feedback
		if err := db.First(&saved, body.Data.ID).Error; err != nil {
			t.Fatal(err)
		}
		if got != want || saved.AppVersion != want {
			t.Errorf("%q: answered %q, saved %q, want %q", agent, got, saved.AppVersion, want)
		}
	}
}
