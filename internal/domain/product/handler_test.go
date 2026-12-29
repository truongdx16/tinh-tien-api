package product_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"tinh-tien-api/internal/domain/product"
)

func (f fixture) send(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	h := product.NewHandler(f.svc)
	r := chi.NewRouter()
	r.Post("/products", h.CreateProduct)
	r.Put("/products/{id}", h.UpdateProduct)
	r.Delete("/products/{id}", h.DeleteProduct)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	var out map[string]any
	if err := json.NewDecoder(w.Body).Decode(&out); err != nil {
		t.Fatalf("%s %s: decode: %v", method, path, err)
	}
	return w.Code, out
}

func TestHandlerDeleteProduct(t *testing.T) {
	f := newFixture(t)
	id := f.newProduct(t)
	steps := []struct {
		name, id string
		want     int
	}{
		{"unknown id", uuid.NewString(), http.StatusNotFound},
		{"not a uuid", "abc", http.StatusNotFound},
		{"existing", id, http.StatusOK},
		{"already deleted", id, http.StatusNotFound},
	}
	for _, s := range steps {
		code, body := f.send(t, http.MethodDelete, "/products/"+s.id, "")
		if code != s.want {
			t.Errorf("%s: %d %v, want %d", s.name, code, body, s.want)
		}
		if s.want == http.StatusNotFound && body["message"] != "product not found" {
			t.Errorf("%s: message = %v", s.name, body["message"])
		}
	}
}

func TestHandlerUpdateProductUnit(t *testing.T) {
	f := newFixture(t)
	id := f.newProduct(t)

	code, body := f.send(t, http.MethodPut, "/products/"+id, `{"unit_id":"`+f.bunch.ID.String()+`"}`)
	if code != http.StatusOK {
		t.Fatalf("update: %d %v", code, body)
	}
	if got := body["data"].(map[string]any)["unit_id"]; got != f.bunch.ID.String() {
		t.Errorf("unit_id = %v, want %s", got, f.bunch.ID)
	}

	if code, body = f.send(t, http.MethodPut, "/products/"+id, `{"unit_id":"`+uuid.NewString()+`"}`); code != http.StatusBadRequest {
		t.Errorf("unknown unit: %d %v, want 400", code, body)
	}
	if code, body = f.send(t, http.MethodPut, "/products/"+uuid.NewString(), `{"name":"A"}`); code != http.StatusNotFound {
		t.Errorf("unknown product: %d %v, want 404", code, body)
	}
}

func TestHandlerCreateProductActive(t *testing.T) {
	f := newFixture(t)
	for body, want := range map[string]bool{
		`{"name":"A"}`:                true,
		`{"name":"B","active":true}`:  true,
		`{"name":"C","active":false}`: false,
	} {
		code, out := f.send(t, http.MethodPost, "/products", body)
		if code != http.StatusCreated {
			t.Fatalf("%s: %d %v", body, code, out)
		}
		if got := out["data"].(map[string]any)["active"]; got != want {
			t.Errorf("%s: active = %v, want %v", body, got, want)
		}
	}
}
