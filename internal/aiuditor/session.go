package aiuditor

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

type sessionKey struct{}
type browserSession struct{ authorization, token string }

// TakeBrowserSession separates paired browser credentials from provider auth.
// A standalone Authorization header keeps its provider meaning.
func TakeBrowserSession(r *http.Request) (*http.Request, error) {
	tokens := r.Header.Values("X-Auth-Session-Token")
	if len(tokens) == 0 {
		return r, nil
	}
	auth := r.Header.Values("Authorization")
	if len(tokens) != 1 || len(auth) != 1 || !strings.HasPrefix(auth[0], "Bearer ") ||
		!validSessionPart(auth[0][len("Bearer "):]) || !validSessionPart(tokens[0]) {
		return nil, errors.New("invalid browser session headers")
	}
	session := browserSession{auth[0], tokens[0]}
	clean := r.WithContext(r.Context())
	if r.Header.Get("X-Conductor-Local-Only") != "true" {
		clean = r.WithContext(context.WithValue(r.Context(), sessionKey{}, session))
	}
	clean.Header = r.Header.Clone()
	clean.Header.Del("Authorization")
	clean.Header.Del("X-Auth-Session-Token")
	return clean, nil
}

func validSessionPart(value string) bool {
	if value == "" {
		return false
	}
	for _, ch := range value {
		if ch <= ' ' || ch >= 127 || ch == ',' {
			return false
		}
	}
	return true
}
