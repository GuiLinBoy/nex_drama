package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNexUserAdminAuthAndCSRF(t *testing.T) {
	cookieHex := strings.Repeat("a", 64)
	role := "admin"
	userCenter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/session" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Cookie") != "user_session="+cookieHex {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"user": map[string]any{
				"userId":      "0123456789abcdef0123456789abcdef",
				"handle":      "boss",
				"displayName": "Boss Admin",
				"role":        role,
			},
			"csrfToken": "csrf-xyz",
		})
	}))
	defer userCenter.Close()

	a := NewAuthenticator(Options{
		ServiceURL:     userCenter.URL,
		LoginURL:       userCenter.URL + "/login",
		PublicOrigin:   "https://drama.nexorai.com.cn",
		RequireAdmin:   true,
		MCPBearerToken: "mcp-secret-token",
	})

	protected := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, _ := SessionFromContext(r.Context())
		_ = json.NewEncoder(w).Encode(sess)
	}))

	// 1. Missing cookie -> 401
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing cookie: got %d, want 401", rec.Code)
	}

	// 2. Valid admin cookie on GET -> 200
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Cookie", "user_session="+cookieHex)
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid admin GET: got %d, want 200", rec.Code)
	}

	// 3. POST without CSRF -> 403
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/projects", nil)
	req.Header.Set("Cookie", "user_session="+cookieHex)
	req.Header.Set("Origin", "https://drama.nexorai.com.cn")
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST missing CSRF: got %d, want 403", rec.Code)
	}

	// 4. POST with valid Origin + CSRF -> 200
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/projects", nil)
	req.Header.Set("Cookie", "user_session="+cookieHex)
	req.Header.Set("Origin", "https://drama.nexorai.com.cn")
	req.Header.Set("X-CSRF-Token", "csrf-xyz")
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST valid CSRF: got %d, want 200", rec.Code)
	}

	// 5. Non-admin role -> 403 ADMIN_REQUIRED
	role = "user"
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Cookie", "user_session="+cookieHex)
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin user: got %d, want 403", rec.Code)
	}

	// 6. Valid MCP Bearer token -> 200 even on POST without cookie
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer mcp-secret-token")
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid MCP bearer: got %d, want 200", rec.Code)
	}
}
