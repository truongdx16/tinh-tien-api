package apprelease_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tinh-tien-api/internal/domain/apprelease"
)

type memStore map[string]string

func (m memStore) Get(k string) (string, error) { return m[k], nil }
func (m memStore) Set(k, v string) error        { m[k] = v; return nil }

func ptr[T any](v T) *T { return &v }

// publish does what the app repo's `make release` does.
func publish(t *testing.T, dir, version string, build int) {
	t.Helper()
	apk := filepath.Join(dir, "apk")
	if err := os.MkdirAll(apk, 0o755); err != nil {
		t.Fatal(err)
	}
	file := "tinh_tien-" + version + ".apk"
	raw, _ := json.Marshal(apprelease.Manifest{
		Version: version, Build: build, File: file, Notes: "Sửa lỗi", Size: 3, SHA256: "ABCD", ReleasedAt: "2026-11-20T01:46:41Z",
	})
	for name, content := range map[string][]byte{file: []byte("apk"), "latest.json": raw} {
		if err := os.WriteFile(filepath.Join(apk, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSwitch(t *testing.T) {
	dir := t.TempDir()
	svc := apprelease.NewService(memStore{}, dir, "https://x.test/")
	publish(t, dir, "2.0.4", 9)

	if r, err := svc.Offered(); err != nil || r.Build != 9 {
		t.Fatalf("on by default: %+v, %v", r, err)
	}
	if _, err := svc.Update(apprelease.UpdateRequest{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	// Installed apps read build 0 and an empty url as "up to date".
	if r, err := svc.Offered(); err != nil || *r != (apprelease.Release{}) {
		t.Fatalf("off: %+v, %v", r, err)
	}
	// A new upload waits until the owner turns updates on.
	publish(t, dir, "2.0.5", 10)
	if r, _ := svc.Offered(); r.Build != 0 {
		t.Fatalf("a new upload went out while off: %+v", r)
	}
	// Whoever looks for it in the settings finds it, never as mandatory.
	if _, err := svc.Update(apprelease.UpdateRequest{Build: 10, MinBuild: ptr(10)}); err != nil {
		t.Fatal(err)
	}
	if r, err := svc.Latest(); err != nil || r.Build != 10 || r.URL == "" || r.MinBuild != 0 {
		t.Fatalf("looked for while off: %+v, %v", r, err)
	}
	st, err := svc.Status()
	if err != nil || st.Enabled || st.Release.Build != 10 || len(st.Files) != 2 {
		t.Fatalf("status: %+v, %v", st, err)
	}
	for _, f := range st.Files {
		if f.Current != (f.Name == "tinh_tien-2.0.5.apk") {
			t.Errorf("current: %+v", f)
		}
	}
	if _, err := svc.Update(apprelease.UpdateRequest{Enabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if r, _ := svc.Offered(); r.Build != 10 || r.MinBuild != 10 {
		t.Fatalf("on again: %+v", r)
	}
	if r, _ := svc.Latest(); r.Build != 10 || r.MinBuild != 10 {
		t.Fatalf("looked for while on: %+v", r)
	}
}

func TestEditRelease(t *testing.T) {
	dir := t.TempDir()
	svc := apprelease.NewService(memStore{}, dir, "https://x.test")

	if st, err := svc.Status(); err != nil || st.Release != nil || st.Files == nil {
		t.Fatalf("nothing uploaded: %+v, %v", st, err)
	}
	if _, err := svc.Update(apprelease.UpdateRequest{Build: 9, Notes: ptr("x")}); !errors.Is(err, apprelease.ErrNoRelease) {
		t.Fatalf("edit without a release: %v", err)
	}

	publish(t, dir, "2.0.4", 9)
	if _, err := svc.Update(apprelease.UpdateRequest{Build: 9, Notes: ptr(" Nhanh hơn "), MinBuild: ptr(8)}); err != nil {
		t.Fatal(err)
	}
	want := apprelease.Release{
		Version: "2.0.4", Build: 9, URL: "https://x.test/uploads/apk/tinh_tien-2.0.4.apk", Notes: "Nhanh hơn",
		MinBuild: 8, Size: 3, SHA256: "abcd", ReleasedAt: "2026-11-20T01:46:41Z",
	}
	if r, err := svc.Offered(); err != nil || *r != want {
		t.Fatalf("got %+v, %v; want %+v", r, err, want)
	}

	// Refused edits change nothing, the switch included.
	for name, tt := range map[string]struct {
		req  apprelease.UpdateRequest
		want error
	}{
		"other build":     {apprelease.UpdateRequest{Build: 8, Notes: ptr("x")}, apprelease.ErrReleaseChanged},
		"negative":        {apprelease.UpdateRequest{Build: 9, MinBuild: ptr(-1)}, apprelease.ErrInvalidMinBuild},
		"above the build": {apprelease.UpdateRequest{Build: 9, MinBuild: ptr(10)}, apprelease.ErrInvalidMinBuild},
		"long notes":      {apprelease.UpdateRequest{Build: 9, Notes: ptr(strings.Repeat("đ", 2001))}, apprelease.ErrNotesTooLong},
	} {
		tt.req.Enabled = ptr(false)
		if _, err := svc.Update(tt.req); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tt.want)
		}
	}
	if r, _ := svc.Offered(); *r != want {
		t.Errorf("a refused edit changed the release: %+v", r)
	}

	// No temporary file is left, and the file stays readable by nginx.
	files, _ := os.ReadDir(filepath.Join(dir, "apk"))
	if len(files) != 2 {
		t.Errorf("files left: %v", files)
	}
	if info, _ := os.Stat(filepath.Join(dir, "apk", "latest.json")); info.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", info.Mode())
	}
}
