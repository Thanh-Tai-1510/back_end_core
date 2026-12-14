package auth

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/danielgtaylor/huma/v2"
)

// Config is what the middleware needs from main.go.
type Config struct {
	// Users authenticates session tokens (cookie or bearer). Nil = no user can sign in yet.
	Users Authenticator
	// Services authenticates delegation tokens and integration API keys. Nil = internal routes closed.
	Services Authenticator
	// CookieName is the session cookie read for AudienceUser operations.
	CookieName string
	// AllowedOrigins are the browser origins allowed to send cookie-authenticated
	// state-changing requests (CSRF protection, together with SameSite=Lax).
	AllowedOrigins []string
}

// Middleware enforces every operation's Rule. It is installed once on the huma API.
func Middleware(api huma.API, cfg Config) func(ctx huma.Context, next func(huma.Context)) {
	deny := func(ctx huma.Context, err error) {
		_ = huma.WriteErr(api, ctx, statusOf(err), messageOf(err), err)
	}

	return func(ctx huma.Context, next func(huma.Context)) {
		rule, ok := RuleOf(ctx.Operation())
		if !ok {
			// server.New refuses to start in this case; never fail open if it slips through.
			deny(ctx, apperror.Forbidden("operation has no access declaration"))
			return
		}
		if rule.Audience == AudiencePublic {
			next(ctx)
			return
		}

		cred, fromCookie := credentials(ctx, cfg.CookieName, rule.Audience == AudienceUser)
		if cred == "" {
			deny(ctx, apperror.Unauthorized("authentication required"))
			return
		}
		if fromCookie && unsafeMethod(ctx.Method()) && !originAllowed(ctx, cfg.AllowedOrigins) {
			deny(ctx, apperror.Forbidden("request origin is not allowed"))
			return
		}

		authn := cfg.Users
		if rule.Audience == AudienceService {
			authn = cfg.Services
		}
		if authn == nil {
			deny(ctx, apperror.Unauthorized("authentication required"))
			return
		}

		p, err := authn.Authenticate(ctx.Context(), Credentials{Token: cred, FromCookie: fromCookie})
		switch {
		case errors.Is(err, ErrNoCredentials) || err == nil && p == nil:
			deny(ctx, apperror.Unauthorized("invalid or expired credentials"))
			return
		case err != nil:
			deny(ctx, err)
			return
		}

		// A user session must never reach an internal route, and a service token must
		// never act as a user on a user route, whatever permissions it carries (GO6).
		if rule.Audience == AudienceService && p.Kind == KindUser ||
			rule.Audience == AudienceUser && p.Kind != KindUser {
			deny(ctx, apperror.Forbidden("credential type not accepted on this route"))
			return
		}
		if !p.Has(rule.Permission) {
			deny(ctx, apperror.Forbidden("missing permission "+rule.Permission))
			return
		}

		next(huma.WithContext(ctx, WithPrincipal(ctx.Context(), p)))
	}
}

// credentials reads the bearer token, or for user routes the session cookie.
// The Authorization header wins so a mobile client is never confused by a stale cookie.
func credentials(ctx huma.Context, cookieName string, allowCookie bool) (token string, fromCookie bool) {
	if h := ctx.Header("Authorization"); h != "" {
		scheme, tok, ok := strings.Cut(h, " ")
		if ok && strings.EqualFold(scheme, "Bearer") {
			return strings.TrimSpace(tok), false
		}
		return "", false
	}
	if !allowCookie || cookieName == "" {
		return "", false
	}
	if c, err := huma.ReadCookie(ctx, cookieName); err == nil && c.Value != "" {
		return c.Value, true
	}
	return "", false
}

func unsafeMethod(m string) bool {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// originAllowed is the CSRF check for cookie-authenticated writes. Browsers always send
// Origin on cross-site POST/PUT/PATCH/DELETE; a missing Origin falls back to Referer.
func originAllowed(ctx huma.Context, allowed []string) bool {
	origin := ctx.Header("Origin")
	if origin == "" {
		ref, err := url.Parse(ctx.Header("Referer"))
		if err != nil || ref.Host == "" {
			return false
		}
		origin = ref.Scheme + "://" + ref.Host
	}
	return slices.Contains(allowed, origin)
}

func statusOf(err error) int {
	var se huma.StatusError
	if errors.As(err, &se) {
		return se.GetStatus()
	}
	return http.StatusInternalServerError
}

func messageOf(err error) string {
	var ae *apperror.AppError
	if errors.As(err, &ae) {
		return ae.Message
	}
	return "internal server error"
}
