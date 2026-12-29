package mobile

import (
	"net/http"
	"regexp"
)

// The mobile app's User-Agent: TinhTien/2.0.4+9 (Android). Browsers (the web
// app) and older apps send something else.
var appUserAgent = regexp.MustCompile(`^TinhTien/(\d{1,5}(?:\.\d{1,5}){0,3}(?:\+\d{1,9})? \([A-Za-z]{1,16}\))$`)

// appVersion is the app version and platform a request comes from, such as
// "2.0.4+9 (Android)", or "" when unknown.
func appVersion(r *http.Request) string {
	if m := appUserAgent.FindStringSubmatch(r.UserAgent()); m != nil {
		return m[1]
	}
	return ""
}
