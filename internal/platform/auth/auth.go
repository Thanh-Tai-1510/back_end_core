// Package auth is the access-control mechanism every route goes through.
//
// Each operation declares who may call it, in its huma Metadata:
//
//	Metadata: auth.Public()                  // anyone
//	Metadata: auth.Require("settings.write") // a signed-in user holding that permission
//	Metadata: auth.Internal("runs.write")    // a service (delegation token or integration key) with that scope
//
// server.New refuses to start if an operation declares nothing, and the Middleware
// denies such an operation at runtime as a second line of defence (rule GO5).
//
// This package knows no user, session or permission table. Who the caller is gets
// decided by the Authenticators that main.go passes in (the auth module, from P3).
package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/danielgtaylor/huma/v2"
)

// metadataKey is where an operation's Rule is stored in huma.Operation.Metadata.
const metadataKey = "auth"

// Security scheme names used in the OpenAPI document.
const (
	SchemeSession    = "session"
	SchemeBearer     = "bearer"
	SchemeDelegation = "delegation"
)

// Audience says which kind of caller an operation accepts.
type Audience int

const (
	// AudiencePublic accepts anyone, authenticated or not.
	AudiencePublic Audience = iota + 1
	// AudienceUser accepts a signed-in user (session cookie or bearer session token).
	AudienceUser
	// AudienceService accepts a service: a delegation token or an integration API key.
	// User sessions are refused, even with the right permission (rule GO6).
	AudienceService
)

// Rule is one operation's access declaration.
type Rule struct {
	Audience   Audience
	Permission string // empty for AudiencePublic
}

// Public declares an operation anyone may call.
func Public() map[string]any {
	return map[string]any{metadataKey: Rule{Audience: AudiencePublic}}
}

// Require declares an operation for signed-in users holding permission.
func Require(permission string) map[string]any {
	mustPermission(permission)
	return map[string]any{metadataKey: Rule{Audience: AudienceUser, Permission: permission}}
}

// Internal declares an operation for services whose credential carries scope.
func Internal(scope string) map[string]any {
	mustPermission(scope)
	return map[string]any{metadataKey: Rule{Audience: AudienceService, Permission: scope}}
}

// mustPermission catches typos at registration time; permissions are code constants,
// so a bad one is a programming error.
func mustPermission(p string) {
	if p == "" || strings.ContainsAny(p, " \t\n") {
		panic(fmt.Sprintf("auth: invalid permission %q", p))
	}
}

// RuleOf returns the operation's declared rule.
func RuleOf(op *huma.Operation) (Rule, bool) {
	if op == nil || op.Metadata == nil {
		return Rule{}, false
	}
	r, ok := op.Metadata[metadataKey].(Rule)
	return r, ok
}

// Kind says how a principal proved who it is.
type Kind string

// Principal kinds.
const (
	KindUser        Kind = "user"        // session token
	KindService     Kind = "service"     // delegation token issued by this API
	KindIntegration Kind = "integration" // long-lived integration API key (n8n...)
)

// Principal is the authenticated caller of a request.
type Principal struct {
	Kind      Kind
	SubjectID string // user ID, or integration ID
	SessionID string // session the request belongs to (users, and services acting for a user)
	RunID     string // agent run a delegation token was issued for

	// Permissions holds permission names for users and scopes for services.
	Permissions []string
}

// Has reports whether p holds permission. The slice is small (tens of entries),
// so a linear scan beats building a map on every request.
func (p *Principal) Has(permission string) bool {
	return p != nil && slices.Contains(p.Permissions, permission)
}

// Credentials are what the middleware extracted from the request.
type Credentials struct {
	// Token comes from "Authorization: Bearer <token>" or, for users, the session cookie.
	Token string
	// FromCookie is true when Token came from the session cookie, so CSRF checks apply.
	FromCookie bool
}

// ErrNoCredentials is returned by an Authenticator that does not recognise the token
// (e.g. a delegation verifier given a session token). The middleware answers 401.
var ErrNoCredentials = errors.New("auth: credentials not recognised")

// Authenticator turns credentials into a principal. Return ErrNoCredentials when the
// token is not one this authenticator handles; any *apperror.AppError reaches the client.
type Authenticator interface {
	Authenticate(ctx context.Context, cred Credentials) (*Principal, error)
}

// AuthenticatorFunc adapts a function to Authenticator.
type AuthenticatorFunc func(ctx context.Context, cred Credentials) (*Principal, error)

// Authenticate implements Authenticator.
func (f AuthenticatorFunc) Authenticate(ctx context.Context, cred Credentials) (*Principal, error) {
	return f(ctx, cred)
}

// Chain tries each authenticator in order and returns the first that recognises the
// credentials, e.g. Chain(delegationVerifier, integrationKeys) for internal routes.
func Chain(as ...Authenticator) Authenticator {
	return AuthenticatorFunc(func(ctx context.Context, cred Credentials) (*Principal, error) {
		for _, a := range as {
			if a == nil {
				continue
			}
			p, err := a.Authenticate(ctx, cred)
			if errors.Is(err, ErrNoCredentials) {
				continue
			}
			return p, err
		}
		return nil, ErrNoCredentials
	})
}

type principalKey struct{}

// WithPrincipal stores p in ctx. Tests use it to call services as a given user.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// FromContext returns the request's principal, or nil on a public operation called anonymously.
func FromContext(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalKey{}).(*Principal)
	return p
}

// CheckDeclared returns an error naming every operation without an access declaration.
// server.New calls it at startup; tests call it to fail fast (rule GO5).
func CheckDeclared(oapi *huma.OpenAPI) error {
	var missing []string
	for path, item := range oapi.Paths {
		for method, op := range map[string]*huma.Operation{
			"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch,
			"DELETE": item.Delete, "HEAD": item.Head, "OPTIONS": item.Options,
		} {
			if op == nil {
				continue
			}
			if _, ok := RuleOf(op); !ok {
				missing = append(missing, method+" "+path)
			}
		}
	}
	if len(missing) == 0 {
		return nil
	}
	sort.Strings(missing)
	return fmt.Errorf("operations without auth.Public/Require/Internal: %s", strings.Join(missing, ", "))
}

// DocumentSecurity is a huma OnAddOperation hook: it copies each rule into the
// operation's OpenAPI security requirement, so generated clients know what to send.
func DocumentSecurity(_ *huma.OpenAPI, op *huma.Operation) {
	r, ok := RuleOf(op)
	if !ok {
		return
	}
	switch r.Audience {
	case AudienceUser:
		op.Security = []map[string][]string{{SchemeSession: {}}, {SchemeBearer: {}}}
	case AudienceService:
		op.Security = []map[string][]string{{SchemeDelegation: {r.Permission}}}
	case AudiencePublic:
		op.Security = []map[string][]string{} // explicitly none
	}
	if r.Permission != "" {
		if op.Extensions == nil {
			op.Extensions = map[string]any{}
		}
		op.Extensions["x-permission"] = r.Permission
	}
}

// SecuritySchemes are the OpenAPI components matching DocumentSecurity.
func SecuritySchemes(cookieName string) map[string]*huma.SecurityScheme {
	return map[string]*huma.SecurityScheme{
		SchemeSession:    {Type: "apiKey", In: "cookie", Name: cookieName, Description: "Web session cookie"},
		SchemeBearer:     {Type: "http", Scheme: "bearer", Description: "Session token (mobile)"},
		SchemeDelegation: {Type: "http", Scheme: "bearer", BearerFormat: "JWT", Description: "Delegation token or integration API key; internal routes only"},
	}
}
