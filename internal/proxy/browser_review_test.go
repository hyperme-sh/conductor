package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hyperme-sh/hypermesh-conductor/internal/aiuditor"
	"github.com/hyperme-sh/hypermesh-conductor/internal/config"
)

func TestBrowserCredentialsOnlyReachRemoteReview(t *testing.T) {
	for _, locality := range []string{"remote", "local"} {
		t.Run(locality, func(t *testing.T) {
			var reviews, calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("Authorization") != "" || r.Header.Get("X-Auth-Session-Token") != "" {
					t.Error("browser credentials reached provider")
				}
				io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
			}))
			defer upstream.Close()
			cfg, dir := serviceConfig(t, upstream.URL)
			cfg.Cheap.Locality = locality
			authority := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reviews.Add(1)
				raw, _ := io.ReadAll(r.Body)
				if strings.Contains(string(raw), "synthetic-browser") {
					t.Error("browser material in review envelope")
				}
				bearer, token := "", ""
				if locality == "remote" {
					bearer, token = "Bearer synthetic-browser-user", "synthetic-browser-session"
				}
				if r.Header.Get("Authorization") != bearer || r.Header.Get("X-Auth-Session-Token") != token {
					t.Error("unexpected session binding")
				}
				io.WriteString(w, `{"action":"allow","reason":"ok","route":{"allow_models":[{"model_id":"local-small"}]}}`)
			}))
			defer authority.Close()
			cfg.AIU.Mode, cfg.AIU.URL = config.AIUModeHTTP, authority.URL+"/api/v1/aiuditor/review"
			p := New(cfg, aiuditor.ProductionHTTP{URL: cfg.AIU.URL, Client: authority.Client()}, openJournal(t, dir))
			r := request("/v1/chat/completions", "parse", "task", "step", "", `{"messages":[{"role":"user","content":"hello"}]}`)
			r.Header.Set("Authorization", "Bearer synthetic-browser-user")
			r.Header.Set("X-Auth-Session-Token", "synthetic-browser-session")
			result := httptest.NewRecorder()
			p.ServeHTTP(result, r)
			if result.Code != 200 || reviews.Load() < 2 || calls.Load() != 1 {
				t.Fatalf("status %d reviews %d provider calls %d", result.Code, reviews.Load(), calls.Load())
			}
		})
	}
}

func TestAmbiguousBrowserSessionRejected(t *testing.T) {
	for _, values := range [][]string{nil, {"Basic invalid"}, {"Bearer one", "Bearer two"}, {"Bearer one,two"}} {
		r := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		r.Header["Authorization"] = values
		r.Header.Set("X-Auth-Session-Token", "synthetic")
		if _, err := aiuditor.TakeBrowserSession(r); err == nil {
			t.Error("accepted ambiguous session")
		}
	}
}
