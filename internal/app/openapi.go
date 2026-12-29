package app

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"tinh-tien-api/internal/pkg/httputil"
)

//go:embed docs.html
var docsHTML []byte

// Scalar's browser build, gzipped (make scalar-update). Embedded so that
// /docs works without internet access.
//
//go:embed scalar/standalone.js.gz
var scalarJS []byte

func OpenAPIHandler(specPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, err := os.Stat(specPath); err != nil {
			httputil.NotFound(w, "openapi spec not found")
			return
		}
		w.Header().Set("Content-Type", "application/yaml")
		http.ServeFile(w, r, specPath)
	}
}

func DocsHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(docsHTML)
	}
}

// ScalarHandler serves the script of /docs. Browsers keep it and revalidate
// by ETag, so it is downloaded again only after an upgrade.
func ScalarHandler() http.HandlerFunc {
	etag := fmt.Sprintf("%x", sha256.Sum256(scalarJS))[:16]
	return func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/javascript; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		h.Set("Vary", "Accept-Encoding")
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			h.Set("Content-Encoding", "gzip")
			h.Set("ETag", `"`+etag+`-gz"`)
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(scalarJS))
			return
		}
		zr, err := gzip.NewReader(bytes.NewReader(scalarJS))
		if err != nil {
			httputil.Fail(w, http.StatusInternalServerError, "failed to read docs script", err.Error())
			return
		}
		h.Set("ETag", `"`+etag+`"`)
		_, _ = io.Copy(w, zr)
	}
}
