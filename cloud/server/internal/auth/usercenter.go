package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"
)

var sessionCookiePattern = regexp.MustCompile(`^user_session=[a-fA-F0-9]{64}$`)

type Session struct {
	UserID      string `json:"userId"`
	Handle      string `json:"handle,omitempty"`
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
	CSRFToken   string `json:"csrfToken,omitempty"`
	ActorType   string `json:"actorType"` // "user" or "agent"
}

type Verdict struct {
	Status  int
	Error   string
	Session *Session
}

type Options struct {
	ServiceURL          string
	LoginURL            string
	PublicOrigin        string
	RequireAdmin        bool
	DevAuthBypass       bool
	DevAdminUserID      string
	DevAdminDisplayName string
	MCPBearerToken      string
	HTTPClient          *http.Client
}

// Authenticator enforces real-time nex_user admin session checks and CSRF protection.
// Matches nex_asset's security model: singleflight dedup for concurrent in-flight requests,
// never caches completed auth verdicts so logout/revocation/role changes take effect immediately.
type Authenticator struct {
	opts       Options
	client     *http.Client
	loginHref  string
	logoutHref string
	group      singleflight.Group
	slots      chan struct{}
}

func NewAuthenticator(opts Options) *Authenticator {
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("redirects refused for identity lookup")
			},
		}
	}
	returnURL := strings.TrimRight(opts.PublicOrigin, "/") + "/"
	loginHref := buildReturnURL(opts.LoginURL, returnURL)
	logoutBase := strings.TrimRight(opts.ServiceURL, "/") + "/logout"
	if u, err := url.Parse(opts.LoginURL); err == nil && u.Scheme != "" && u.Host != "" {
		logoutBase = u.Scheme + "://" + u.Host + "/logout"
	}
	logoutHref := buildReturnURL(logoutBase, returnURL)

	return &Authenticator{
		opts:       opts,
		client:     client,
		loginHref:  loginHref,
		logoutHref: logoutHref,
		slots:      make(chan struct{}, 4),
	}
}

func buildReturnURL(base, returnTo string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	q := u.Query()
	q.Set("return", returnTo)
	u.RawQuery = q.Encode()
	return u.String()
}

func (a *Authenticator) LoginURL() string  { return a.loginHref }
func (a *Authenticator) LogoutURL() string { return a.logoutHref }

type ctxKey struct{}

func SessionFromContext(ctx context.Context) (*Session, bool) {
	s, ok := ctx.Value(ctxKey{}).(*Session)
	return s, ok && s != nil
}

func WithSession(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

func extractIdentityCookie(rawHeader string) string {
	if rawHeader == "" {
		return ""
	}
	parts := strings.Split(rawHeader, ";")
	var found []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, "user_session=") {
			found = append(found, p)
		}
	}
	if len(found) != 1 || !sessionCookiePattern.MatchString(found[0]) {
		return ""
	}
	return found[0]
}

// CheckMachineBearer authenticates MCP / automated Bearer token callers.
func (a *Authenticator) CheckMachineBearer(r *http.Request) (*Session, bool) {
	if a.opts.MCPBearerToken == "" {
		return nil, false
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(authz, "Bearer ") {
		return nil, false
	}
	token := strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
	if token == "" {
		return nil, false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(a.opts.MCPBearerToken)) != 1 {
		return nil, false
	}
	return &Session{
		UserID:      "mcp-machine",
		DisplayName: "Nex MCP Agent",
		Role:        "admin",
		ActorType:   "agent",
	}, true
}

// CheckBrowser verifies the caller's user_session cookie against nex_user in real time.
func (a *Authenticator) CheckBrowser(ctx context.Context, r *http.Request) Verdict {
	if a.opts.DevAuthBypass {
		return Verdict{
			Status: http.StatusOK,
			Session: &Session{
				UserID:      a.opts.DevAdminUserID,
				Handle:      "dev-admin",
				DisplayName: a.opts.DevAdminDisplayName,
				Role:        "admin",
				CSRFToken:   "dev-csrf-token",
				ActorType:   "user",
			},
		}
	}

	cookie := extractIdentityCookie(r.Header.Get("Cookie"))
	if cookie == "" {
		return Verdict{Status: http.StatusUnauthorized, Error: "AUTH_REQUIRED"}
	}

	sum := sha256.Sum256([]byte(cookie))
	key := hex.EncodeToString(sum[:])

	val, _, _ := a.group.Do(key, func() (any, error) {
		return a.queryUserCenter(ctx, cookie), nil
	})
	return val.(Verdict)
}

func (a *Authenticator) queryUserCenter(ctx context.Context, cookie string) Verdict {
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	case <-ctx.Done():
		return Verdict{Status: http.StatusServiceUnavailable, Error: "USER_CENTER_UNAVAILABLE"}
	}

	sessionEndpoint := strings.TrimRight(a.opts.ServiceURL, "/") + "/v1/session"
	var resp *http.Response
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, sessionEndpoint, nil)
		if reqErr != nil {
			cancel()
			return Verdict{Status: http.StatusServiceUnavailable, Error: "USER_CENTER_UNAVAILABLE"}
		}
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Accept", "application/json")
		resp, err = a.client.Do(req)
		if err != nil {
			cancel()
			return Verdict{Status: http.StatusServiceUnavailable, Error: "USER_CENTER_UNAVAILABLE"}
		}
		if resp.StatusCode != http.StatusTooManyRequests || attempt == 2 {
			defer cancel()
			break
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		cancel()
		time.Sleep(time.Duration(100*(attempt+1)) * time.Millisecond)
	}
	if resp == nil {
		return Verdict{Status: http.StatusServiceUnavailable, Error: "USER_CENTER_UNAVAILABLE"}
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return Verdict{Status: http.StatusUnauthorized, Error: "AUTH_REQUIRED"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Verdict{Status: http.StatusServiceUnavailable, Error: "USER_CENTER_UNAVAILABLE"}
	}

	var payload struct {
		User struct {
			UserID      string `json:"userId"`
			Handle      string `json:"handle"`
			DisplayName string `json:"displayName"`
			Role        string `json:"role"`
		} `json:"user"`
		CSRFToken string `json:"csrfToken"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&payload); err != nil {
		return Verdict{Status: http.StatusServiceUnavailable, Error: "USER_CENTER_UNAVAILABLE"}
	}
	if payload.User.UserID == "" || payload.User.Role == "" || payload.CSRFToken == "" {
		return Verdict{Status: http.StatusServiceUnavailable, Error: "USER_CENTER_UNAVAILABLE"}
	}
	if a.opts.RequireAdmin && payload.User.Role != "admin" {
		return Verdict{Status: http.StatusForbidden, Error: "ADMIN_REQUIRED"}
	}
	displayName := payload.User.DisplayName
	if displayName == "" {
		displayName = payload.User.Handle
	}
	if displayName == "" {
		displayName = payload.User.UserID
	}
	return Verdict{
		Status: http.StatusOK,
		Session: &Session{
			UserID:      payload.User.UserID,
			Handle:      payload.User.Handle,
			DisplayName: displayName,
			Role:        payload.User.Role,
			CSRFToken:   payload.CSRFToken,
			ActorType:   "user",
		},
	}
}

// Middleware protects API routes with nex_user admin auth + CSRF validation on write methods.
func (a *Authenticator) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")

		// Check machine Bearer token first (MCP / programmatic callers)
		if sess, ok := a.CheckMachineBearer(r); ok {
			next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), sess)))
			return
		}

		verdict := a.CheckBrowser(r.Context(), r)
		if verdict.Status != http.StatusOK {
			writeAuthError(w, verdict.Status, verdict.Error, a.loginHref)
			return
		}

		// Enforce strict same-origin + CSRF token for browser state-changing requests.
		if !isSafeMethod(r.Method) && !a.opts.DevAuthBypass {
			origin := strings.TrimRight(r.Header.Get("Origin"), "/")
			csrf := r.Header.Get("X-CSRF-Token")
			if origin != strings.TrimRight(a.opts.PublicOrigin, "/") ||
				subtle.ConstantTimeCompare([]byte(csrf), []byte(verdict.Session.CSRFToken)) != 1 {
				writeAuthError(w, http.StatusForbidden, "CSRF_INVALID", a.loginHref)
				return
			}
		}

		next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), verdict.Session)))
	})
}

func isSafeMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func writeAuthError(w http.ResponseWriter, status int, code, loginURL string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":    code,
		"loginUrl": loginURL,
	})
}
