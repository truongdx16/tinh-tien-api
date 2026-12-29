package app_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"gopkg.in/yaml.v3"

	"tinh-tien-api/internal/app"
)

const specFile = "../../api/openapi.yaml"

// Routes that are not part of the documented API.
var undocumented = map[string]bool{"/openapi.yaml": true, "/docs": true, "/api/docs/scalar.js": true, "/uploads/*": true}

// The spec is written by hand: every route must be in it, and nothing else.
func TestOpenAPIMatchesRoutes(t *testing.T) {
	raw, err := os.ReadFile(specFile)
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parse spec: %v", err)
	}
	documented := map[string]bool{}
	for path, ops := range spec.Paths {
		for method := range ops {
			documented[strings.ToUpper(method)+" "+path] = true
		}
	}

	routes := map[string]bool{}
	err = chi.Walk(app.NewRouter(app.Handlers{}).(chi.Routes),
		func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			route = strings.TrimSuffix(route, "/")
			if !undocumented[route] {
				routes[method+" "+route] = true
			}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}

	for r := range routes {
		if !documented[r] {
			t.Errorf("route missing from api/openapi.yaml: %s", r)
		}
	}
	for d := range documented {
		if !routes[d] {
			t.Errorf("api/openapi.yaml documents a route that does not exist: %s", d)
		}
	}
}

func TestOpenAPIReferencesExist(t *testing.T) {
	raw, err := os.ReadFile(specFile)
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Components map[string]map[string]yaml.Node `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parse spec: %v", err)
	}
	for _, m := range regexp.MustCompile(`#/components/(\w+)/(\w+)`).FindAllStringSubmatch(string(raw), -1) {
		if _, ok := spec.Components[m[1]][m[2]]; !ok {
			t.Errorf("unknown reference %s", m[0])
		}
	}
}

// The side list of /docs is built from x-tagGroups.
func TestOpenAPITagsAreGrouped(t *testing.T) {
	raw, err := os.ReadFile(specFile)
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Tags []struct {
			Name string `yaml:"name"`
		} `yaml:"tags"`
		Groups []struct {
			Tags []string `yaml:"tags"`
		} `yaml:"x-tagGroups"`
		Paths map[string]map[string]struct {
			Tags []string `yaml:"tags"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parse spec: %v", err)
	}
	grouped := map[string]int{}
	for _, g := range spec.Groups {
		for _, tag := range g.Tags {
			grouped[tag]++
		}
	}
	for _, tag := range spec.Tags {
		if grouped[tag.Name] != 1 {
			t.Errorf("tag %q is in %d groups of x-tagGroups, want 1", tag.Name, grouped[tag.Name])
		}
	}
	for path, ops := range spec.Paths {
		for method, op := range ops {
			if len(op.Tags) != 1 || grouped[op.Tags[0]] == 0 {
				t.Errorf("%s %s: tags %v are not in x-tagGroups", method, path, op.Tags)
			}
		}
	}
}

// /docs must work without internet access.
func TestDocsPageIsSelfContained(t *testing.T) {
	r := app.NewRouter(app.Handlers{})
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	page := get("/docs").Body.String()
	if ext := regexp.MustCompile(`(?:src|href)="(?:https?:)?//[^"]*"`).FindAllString(page, -1); ext != nil {
		t.Errorf("/docs loads from other hosts: %v", ext)
	}
	src := regexp.MustCompile(`<script src="([^"]+)"`).FindStringSubmatch(page)
	if src == nil {
		t.Fatal("/docs has no script")
	}

	plain := get(src[1])
	if plain.Code != http.StatusOK || !strings.Contains(plain.Body.String(), "createApiReference") {
		t.Fatalf("%s: %d, %d bytes, want the Scalar script", src[1], plain.Code, plain.Body.Len())
	}
	zipped := get(src[1], "Accept-Encoding", "gzip, br")
	if zipped.Header().Get("Content-Encoding") != "gzip" || zipped.Body.Len() >= plain.Body.Len() {
		t.Errorf("gzip: encoding %q, %d bytes", zipped.Header().Get("Content-Encoding"), zipped.Body.Len())
	}
	if again := get(src[1], "Accept-Encoding", "gzip", "If-None-Match", zipped.Header().Get("ETag")); again.Code != http.StatusNotModified {
		t.Errorf("cached: %d, want 304", again.Code)
	}
}

func TestCheckDemoDatabase(t *testing.T) {
	for name, ok := range map[string]bool{
		"tinh_tien_demo": true, "tinh_tien_test": true,
		"tinh_tien": false, "tinh_tien_go": false, "demo": false, "": false,
	} {
		if err := app.CheckDemoDatabase(name); (err == nil) != ok {
			t.Errorf("CheckDemoDatabase(%q) = %v, want ok=%v", name, err, ok)
		}
	}
}
