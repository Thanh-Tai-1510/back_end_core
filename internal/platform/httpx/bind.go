package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/apperror"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
)

// sync.Once: safe to call SetupValidator from both server.New and tests
// without registering the tag-name func twice.
var setupOnce sync.Once

// identifierRe: lowercase letters, digits, '_', '.', '-'; must start with a letter or digit.
// Safe in URLs without escaping and fits prefixed keys like "invoice.due_days".
var identifierRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

// SetupValidator configures request binding for the whole process:
//   - validation errors report the json/form/uri name of a field ("email")
//     instead of the Go struct field name ("Email");
//   - the shared `identifier` tag is registered (see identifierRe);
//   - JSON bodies with unknown fields are rejected with 400.
//
// Call it once at startup, before any request is bound. Tests that bind a struct
// using `identifier` must call it too, or the validator panics on the unknown tag.
func SetupValidator() {
	setupOnce.Do(func() {
		// Reject unknown JSON fields: a typo like "descripton" fails loudly with 400
		// instead of silently dropping data. Contract change: callers must not send extras.
		binding.EnableDecoderDisallowUnknownFields = true
		v, ok := binding.Validator.Engine().(*validator.Validate)
		if !ok {
			return
		}
		v.RegisterTagNameFunc(func(f reflect.StructField) string {
			for _, tag := range []string{"json", "form", "uri"} {
				name := strings.Split(f.Tag.Get(tag), ",")[0]
				if name != "" && name != "-" {
					return name
				}
			}
			return f.Name
		})
		// The pattern is a constant, so registration cannot fail at runtime.
		_ = v.RegisterValidation("identifier", func(fl validator.FieldLevel) bool {
			return identifierRe.MatchString(fl.Field().String())
		})
	})
}

// BindJSON decodes the JSON body into dst and validates it using the
// `binding` struct tags. Any failure is returned as a 4xx *apperror.AppError,
// so handlers can pass it straight to httpx.Error.
func BindJSON(c *gin.Context, dst any) error {
	return translate(c.ShouldBindJSON(dst))
}

// BindURI binds and validates path parameters (e.g. /settings/:key) using `uri` tags.
func BindURI(c *gin.Context, dst any) error {
	return translate(c.ShouldBindUri(dst))
}

// BindQuery binds and validates query parameters (e.g. ?status=active) using `form` tags.
func BindQuery(c *gin.Context, dst any) error {
	return translate(c.ShouldBindQuery(dst))
}

// translate maps decoding/validation errors to a client-safe 4xx AppError.
func translate(err error) error {
	if err == nil {
		return nil
	}

	var (
		maxErr    *http.MaxBytesError // body exceeded middleware.BodyLimit while streaming
		numErr    *strconv.NumError   // ?page=abc → strconv fails before validation runs
		syntaxErr *json.SyntaxError
		typeErr   *json.UnmarshalTypeError
		valErrs   validator.ValidationErrors
	)

	switch {
	case errors.As(err, &maxErr):
		return apperror.PayloadTooLarge(fmt.Sprintf("request body must not exceed %d bytes", maxErr.Limit))

	case errors.Is(err, io.EOF):
		return apperror.BadRequest("request body is empty")

	// A truncated body ({"name":"tai") yields io.ErrUnexpectedEOF, not a SyntaxError.
	case errors.Is(err, io.ErrUnexpectedEOF), errors.As(err, &syntaxErr):
		return apperror.BadRequest("request body is not valid JSON")

	case errors.As(err, &typeErr):
		// Field is empty when the whole body has the wrong shape (e.g. [] instead of {}).
		field := typeErr.Field
		if field == "" {
			field = "request body"
		}
		// Report JSON type names; never leak Go type names like httpx.sampleRequest.
		return apperror.BadRequest(fmt.Sprintf("%s has wrong type, expected %s", field, jsonType(typeErr.Type)))

	case errors.As(err, &valErrs):
		msgs := make([]string, 0, len(valErrs))
		for _, fe := range valErrs {
			msgs = append(msgs, fieldMessage(fe))
		}
		return apperror.BadRequest(strings.Join(msgs, "; "))

	case errors.As(err, &numErr):
		return apperror.BadRequest("query parameter must be a number")

	// encoding/json reports this as a plain error: `json: unknown field "x"`.
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		return apperror.BadRequest(strings.TrimPrefix(err.Error(), "json: ") + " in request body")

	default:
		return apperror.BadRequest("invalid request data")
	}
}

// fieldMessage turns one validator error into a readable sentence.
func fieldMessage(fe validator.FieldError) string {
	field := fe.Field()

	// Unit for min/max/len: length for strings, item count for collections,
	// nothing for numbers ("age must be at least 18").
	unit := ""
	switch fe.Kind() {
	case reflect.String:
		unit = " characters"
	case reflect.Slice, reflect.Array, reflect.Map:
		unit = " items"
	}

	switch fe.Tag() {
	case "required":
		return field + " is required"
	case "email":
		return field + " must be a valid email address"
	case "min":
		return fmt.Sprintf("%s must be at least %s%s", field, fe.Param(), unit)
	case "max":
		return fmt.Sprintf("%s must be at most %s%s", field, fe.Param(), unit)
	case "len":
		return fmt.Sprintf("%s must be exactly %s%s", field, fe.Param(), unit)
	case "oneof":
		return fmt.Sprintf("%s must be one of: %s", field, fe.Param())
	case "excludesall":
		return fmt.Sprintf("%s must not contain any of: %s", field, fe.Param())
	case "identifier":
		return field + " may contain only lowercase letters, digits, '_', '.', '-' and must start with a letter or digit"
	default:
		return fmt.Sprintf("%s is invalid (%s)", field, fe.Tag())
	}
}

// jsonType maps a Go type to the JSON type name a client would understand.
func jsonType(t reflect.Type) string {
	if t == nil {
		return "a different type"
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Struct, reflect.Map:
		return "object"
	default:
		return t.Kind().String()
	}
}
