// Package apprelease manages the Android release offered for in-app updates:
// <upload_dir>/apk/latest.json, written next to the APK by the app repo's
// `make release`, and the switch that decides whether apps offer it when opened.
package apprelease

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	ErrNoRelease       = errors.New("no app release")
	ErrInvalidManifest = errors.New("invalid app release manifest")
	ErrReleaseChanged  = errors.New("app release changed")
	ErrInvalidMinBuild = errors.New("min_build must be between 0 and the release build")
	ErrNotesTooLong    = errors.New("notes must have at most 2000 characters")
)

const (
	maxNotesLength = 2000
	manifestName   = "latest.json"

	// keyEnabled is in the settings table and not in latest.json, so that
	// publishing a new APK does not turn updates back on.
	keyEnabled  = "app_update_enabled"
	disabledVal = "0"
	enabledVal  = "1"
)

// Manifest is latest.json.
type Manifest struct {
	Version    string `json:"version"`     // 2.0.4
	Build      int    `json:"build"`       // 6 (Android versionCode)
	File       string `json:"file"`        // tinh_tien-2.0.4+6.apk, in the same folder
	Notes      string `json:"notes"`       // what changed, shown in the app
	MinBuild   int    `json:"min_build"`   // older builds must update (0 = none)
	Size       int64  `json:"size"`        // bytes
	SHA256     string `json:"sha256"`      // hex, checked by the app after download
	ReleasedAt string `json:"released_at"` // RFC3339
}

// Release is what the apps and the admin site are told about a manifest.
type Release struct {
	Version    string `json:"version"`
	Build      int    `json:"build"`
	URL        string `json:"url"`
	Notes      string `json:"notes"`
	MinBuild   int    `json:"min_build"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	ReleasedAt string `json:"released_at"`
}

// File is an APK kept on the server.
type File struct {
	Name       string    `json:"name"`
	URL        string    `json:"url"`
	Size       int64     `json:"size"`
	UploadedAt time.Time `json:"uploaded_at"`
	Current    bool      `json:"current"` // the one of the latest release
}

// Status is the answer of the admin endpoints.
type Status struct {
	Enabled bool     `json:"enabled"`
	Release *Release `json:"release"` // nil: nothing uploaded yet
	Files   []File   `json:"files"`
}

// UpdateRequest changes only the fields sent. Build names the release being
// edited, so an edit never lands on one uploaded in the meantime.
type UpdateRequest struct {
	Enabled  *bool   `json:"enabled"`
	Build    int     `json:"build"`
	Notes    *string `json:"notes"`
	MinBuild *int    `json:"min_build"`
}

// Store keeps the switch (settings.Repository).
type Store interface {
	Get(key string) (string, error)
	Set(key, value string) error
}

type Service struct {
	store   Store
	dir     string
	baseURL string
	mu      sync.Mutex // one edit of latest.json at a time
}

func NewService(store Store, uploadDir, publicBaseURL string) *Service {
	return &Service{
		store:   store,
		dir:     filepath.Join(uploadDir, "apk"),
		baseURL: strings.TrimRight(publicBaseURL, "/"),
	}
}

func (s *Service) enabled() (bool, error) {
	v, err := s.store.Get(keyEnabled)
	return v != disabledVal, err // never set: on, as before the switch existed
}

func (s *Service) manifest() (*Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(s.dir, manifestName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoRelease
	}
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil || m.Build <= 0 {
		return nil, ErrInvalidManifest
	}
	// Only a file of that folder: no path in the name.
	if filepath.Base(m.File) != m.File || !isAPK(m.File) {
		return nil, ErrInvalidManifest
	}
	if _, err := os.Stat(filepath.Join(s.dir, m.File)); errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoRelease
	} else if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Service) release(m *Manifest) *Release {
	return &Release{
		Version: m.Version, Build: m.Build, URL: s.fileURL(m.File), Notes: m.Notes, MinBuild: m.MinBuild,
		Size: m.Size, SHA256: strings.ToLower(m.SHA256), ReleasedAt: m.ReleasedAt,
	}
}

func (s *Service) fileURL(name string) string { return s.baseURL + "/uploads/apk/" + name }

func isAPK(name string) bool { return strings.HasSuffix(strings.ToLower(name), ".apk") }

// Latest is the newest release whatever the switch says, for a user who looks
// for updates in the app's settings. While updates are off nobody is pushed to
// install it, so it is not mandatory either.
func (s *Service) Latest() (*Release, error) {
	on, err := s.enabled()
	if err != nil {
		return nil, err
	}
	m, err := s.manifest()
	if err != nil {
		return nil, err
	}
	r := s.release(m)
	if !on {
		r.MinBuild = 0
	}
	return r, nil
}

// Offered is the release apps show by themselves when opened. While updates
// are off it is an empty release (build 0), which every installed app reads
// as "up to date"; an error status would be shown to the user as a network
// problem.
func (s *Service) Offered() (*Release, error) {
	on, err := s.enabled()
	if err != nil {
		return nil, err
	}
	if !on {
		return &Release{}, nil
	}
	m, err := s.manifest()
	if err != nil {
		return nil, err
	}
	return s.release(m), nil
}

func (s *Service) Status() (*Status, error) {
	on, err := s.enabled()
	if err != nil {
		return nil, err
	}
	st := &Status{Enabled: on, Files: []File{}}
	m, err := s.manifest()
	switch {
	case err == nil:
		st.Release = s.release(m)
	case !errors.Is(err, ErrNoRelease):
		return nil, err
	}

	entries, err := os.ReadDir(s.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		// Hidden files are uploads in progress.
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || !isAPK(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed since
		}
		st.Files = append(st.Files, File{
			Name: e.Name(), URL: s.fileURL(e.Name()), Size: info.Size(), UploadedAt: info.ModTime().UTC(),
			Current: m != nil && m.File == e.Name(),
		})
	}
	sort.SliceStable(st.Files, func(i, j int) bool { return st.Files[i].UploadedAt.After(st.Files[j].UploadedAt) })
	return st, nil
}

func (s *Service) Update(req UpdateRequest) (*Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req.Notes != nil || req.MinBuild != nil {
		if err := s.edit(req); err != nil {
			return nil, err
		}
	}
	// Last: updates are never turned on with half of the changes.
	if req.Enabled != nil {
		v := disabledVal
		if *req.Enabled {
			v = enabledVal
		}
		if err := s.store.Set(keyEnabled, v); err != nil {
			return nil, err
		}
	}
	return s.Status()
}

func (s *Service) edit(req UpdateRequest) error {
	m, err := s.manifest()
	if err != nil {
		return err
	}
	if m.Build != req.Build {
		return ErrReleaseChanged
	}
	if req.Notes != nil {
		notes := strings.TrimSpace(*req.Notes)
		if utf8.RuneCountInString(notes) > maxNotesLength {
			return ErrNotesTooLong
		}
		m.Notes = notes
	}
	if req.MinBuild != nil {
		// Above the release itself, nobody could ever satisfy it.
		if *req.MinBuild < 0 || *req.MinBuild > m.Build {
			return ErrInvalidMinBuild
		}
		m.MinBuild = *req.MinBuild
	}
	return s.write(m)
}

// write replaces latest.json in one step: apps never read half a file.
func (s *Service) write(m *Manifest) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, ".latest-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op once renamed
	_, err = tmp.Write(append(raw, '\n'))
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.dir, manifestName))
}
