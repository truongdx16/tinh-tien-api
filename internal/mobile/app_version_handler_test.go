package mobile

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"tinh-tien-api/internal/domain/apprelease"
)

type alwaysOn struct{}

func (alwaysOn) Get(string) (string, error) { return "", nil }
func (alwaysOn) Set(string, string) error   { return nil }

func TestAppVersionLatest(t *testing.T) {
	dir := t.TempDir()
	h := NewAppVersionMobileHandler(apprelease.NewService(alwaysOn{}, dir, "https://api.example.com/"))
	get := func() (*httptest.ResponseRecorder, map[string]any) {
		w := httptest.NewRecorder()
		h.Latest(w, httptest.NewRequest(http.MethodGet, "/app/version", nil))
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w, body
	}
	write := func(name, content string) {
		if err := os.MkdirAll(filepath.Join(dir, "apk"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "apk", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if w, _ := get(); w.Code != http.StatusNotFound {
		t.Fatalf("no release: %d, want 404", w.Code)
	}

	write("latest.json", `{"version":"2.0.4","build":6,"file":"tinh_tien-2.0.4+6.apk","notes":"Sửa lỗi","min_build":3,"size":10,"sha256":"ABCD"}`)
	if w, _ := get(); w.Code != http.StatusNotFound {
		t.Fatalf("manifest without the apk: %d, want 404", w.Code)
	}

	write("tinh_tien-2.0.4+6.apk", "0123456789")
	w, body := get()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	data := body["data"].(map[string]any)
	if data["url"] != "https://api.example.com/uploads/apk/tinh_tien-2.0.4+6.apk" {
		t.Errorf("url: %v", data["url"])
	}
	if data["build"].(float64) != 6 || data["min_build"].(float64) != 3 || data["sha256"] != "abcd" {
		t.Errorf("data: %v", data)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("answer may be cached")
	}

	// A path in the file name is refused.
	write("latest.json", `{"version":"x","build":7,"file":"../../etc/passwd.apk"}`)
	if w, _ := get(); w.Code != http.StatusInternalServerError {
		t.Fatalf("path traversal: %d, want 500", w.Code)
	}
}

type alwaysOff struct{ alwaysOn }

func (alwaysOff) Get(string) (string, error) { return "0", nil }

func TestAppVersionManualWhileOff(t *testing.T) {
	dir := t.TempDir()
	apk := filepath.Join(dir, "apk")
	if err := os.MkdirAll(apk, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"a.apk":       "0123456789",
		"latest.json": `{"version":"2.0.5","build":10,"file":"a.apk","min_build":10,"size":10}`,
	} {
		if err := os.WriteFile(filepath.Join(apk, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := NewAppVersionMobileHandler(apprelease.NewService(alwaysOff{}, dir, "https://api.example.com"))
	for query, want := range map[string]int{"": 0, "?manual=false": 0, "?manual=true": 10} {
		w := httptest.NewRecorder()
		h.Latest(w, httptest.NewRequest(http.MethodGet, "/app/version"+query, nil))
		var body struct {
			Data apprelease.Release `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%q: %d, %v", query, w.Code, err)
		}
		if body.Data.Build != want || body.Data.MinBuild != 0 {
			t.Errorf("%q: %+v, want build %d", query, body.Data, want)
		}
	}
}
