package core

import (
	stdctx "context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrUnsupportedBindingTarget is returned when Bind is given a non-pointer target.
	ErrUnsupportedBindingTarget = errors.New("core: binding target must be a non-nil pointer to struct")
)

// Validator defines an interface for self-validating request models.
type Validator interface {
	Validate() error
}

// Param returns the URL path parameter matching key.
func (c *Context) Param(key string) string {
	c.mu.RLock()
	if c.params != nil {
		if val, ok := c.params[key]; ok {
			c.mu.RUnlock()
			return val
		}
	}
	c.mu.RUnlock()

	if c.transport != nil {
		return ParamFromTransport(c.transport, key)
	}
	return ""
}

// ParamDefault returns the path parameter matching key or fallback when empty.
func (c *Context) ParamDefault(key, fallback string) string {
	if v := c.Param(key); v != "" {
		return v
	}
	return fallback
}

// ParamInt parses path parameter key as int.
func (c *Context) ParamInt(key string) (int, error) {
	v := c.Param(key)
	if v == "" {
		return 0, fmt.Errorf("core: missing path parameter %q", key)
	}
	return strconv.Atoi(v)
}

// ParamInt64 parses path parameter key as int64.
func (c *Context) ParamInt64(key string) (int64, error) {
	v := c.Param(key)
	if v == "" {
		return 0, fmt.Errorf("core: missing path parameter %q", key)
	}
	return strconv.ParseInt(v, 10, 64)
}

// ParamBool parses path parameter key as bool.
func (c *Context) ParamBool(key string) (bool, error) {
	v := c.Param(key)
	if v == "" {
		return false, fmt.Errorf("core: missing path parameter %q", key)
	}
	return strconv.ParseBool(v)
}

// SetParam manually sets a path parameter value.
func (c *Context) SetParam(key, value string) {
	c.mu.Lock()
	if c.params == nil {
		c.params = make(map[string]string, 4)
	}
	c.params[key] = value
	c.mu.Unlock()
}

// Query returns the URL query parameter matching key.
func (c *Context) Query(key string) string {
	if c.transport == nil {
		return ""
	}
	return c.transport.Query(key)
}

// QueryDefault returns the URL query parameter matching key, or fallback if empty.
func (c *Context) QueryDefault(key, fallback string) string {
	val := c.Query(key)
	if val == "" {
		return fallback
	}
	return val
}

// QueryInt parses query parameter key as int or returns fallback.
func (c *Context) QueryInt(key string, fallback int) int {
	v := c.Query(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

// QueryInt64 parses query parameter key as int64 or returns fallback.
func (c *Context) QueryInt64(key string, fallback int64) int64 {
	v := c.Query(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}

// QueryBool parses query parameter key as bool or returns fallback.
func (c *Context) QueryBool(key string, fallback bool) bool {
	v := c.Query(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

// QuerySlice returns query parameter values supporting repeated keys (?k=a&k=b) and comma-separated values (?k=a,b).
func (c *Context) QuerySlice(key string) []string {
	if c.transport == nil {
		return nil
	}
	return splitMultiValues(c.transport.QueryMulti(key))
}

// FormValue parses form/multipart data lazily and returns the value matching key.
func (c *Context) FormValue(key string) string {
	if c.transport == nil {
		return ""
	}
	return c.transport.FormValue(key)
}

// FormDefault returns form parameter key or fallback when empty.
func (c *Context) FormDefault(key, fallback string) string {
	if v := c.FormValue(key); v != "" {
		return v
	}
	return fallback
}

// FormInt parses form parameter key as int or returns fallback.
func (c *Context) FormInt(key string, fallback int) int {
	v := c.FormValue(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

// FormBool parses form parameter key as bool or returns fallback.
func (c *Context) FormBool(key string, fallback bool) bool {
	v := c.FormValue(key)
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

// FormSlice returns multi-valued or comma-separated form values for key.
func (c *Context) FormSlice(key string) []string {
	if c.transport == nil {
		return nil
	}
	vals := c.collectFormValues()[key]
	return splitMultiValues(vals)
}

// FormFile parses multipart uploads and returns the first file uploaded under key.
func (c *Context) FormFile(key string) (*multipart.FileHeader, error) {
	if c.transport == nil {
		return nil, BadRequest("request is nil")
	}
	return c.transport.FormFile(key)
}

// SaveUploadedFile writes a multipart FileHeader safely to destPath, creating parent directories.
func (c *Context) SaveUploadedFile(fh *multipart.FileHeader, destPath string) error {
	if fh == nil {
		return errors.New("core: uploaded file header cannot be nil")
	}
	src, err := fh.Open()
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()

	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return err
	}
	dst, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer func() { _ = dst.Close() }()

	_, err = io.Copy(dst, src)
	return err
}

// Header returns the incoming request HTTP header for key.
func (c *Context) Header(key string) string {
	if c.transport == nil {
		return ""
	}
	return c.transport.Header(key)
}

// SetHeader sets an outgoing HTTP response header.
func (c *Context) SetHeader(key, value string) {
	if c.transport != nil {
		c.transport.SetHeader(key, value)
	}
}

// PeerIP returns the direct socket peer IP without consulting forwarded headers.
func (c *Context) PeerIP() string {
	if c.transport == nil {
		return ""
	}
	if ip := c.transport.RemoteIP(); ip != nil {
		return ip.String()
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(c.transport.RemoteAddr()))
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(c.transport.RemoteAddr())
}

// ClientIP returns the client IP. It honors X-Forwarded-For / X-Real-IP only when
// the direct peer IP matches App's configured WithTrustedProxies CIDRs.
func (c *Context) ClientIP() string {
	peer := c.PeerIP()
	if c.app != nil && isTrustedPeerIP(peer, c.app.trustedProxies) {
		if xff := c.Header("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.SplitN(xff, ",", 2)[0])
			if first != "" {
				return first
			}
		}
		if xri := strings.TrimSpace(c.Header("X-Real-IP")); xri != "" {
			return xri
		}
	}
	return peer
}

func isTrustedPeerIP(ipStr string, prefixes []netip.Prefix) bool {
	if len(prefixes) == 0 || ipStr == "" {
		return false
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// IsAJAX reports whether X-Requested-With is XMLHttpRequest.
func (c *Context) IsAJAX() bool {
	return strings.EqualFold(c.Header("X-Requested-With"), "XMLHttpRequest")
}

// AcceptedTypes returns normalized media types from the HTTP Accept header in order.
func (c *Context) AcceptedTypes() []string {
	accept := c.Header("Accept")
	if accept == "" {
		return nil
	}
	parts := strings.Split(accept, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		mime := strings.ToLower(strings.TrimSpace(strings.SplitN(p, ";", 2)[0]))
		if mime != "" {
			out = append(out, mime)
		}
	}
	return out
}

func (c *Context) acceptsMedia(targets ...string) bool {
	for _, accepted := range c.AcceptedTypes() {
		for _, target := range targets {
			if accepted == target {
				return true
			}
		}
	}
	return false
}

// WantsJSON reports whether the Accept header requests JSON or client is an AJAX request.
func (c *Context) WantsJSON() bool {
	return c.acceptsMedia("application/json", "text/json") || (c.IsAJAX() && !c.WantsHTML())
}

// WantsXML reports whether the Accept header explicitly requests XML.
func (c *Context) WantsXML() bool {
	return c.acceptsMedia("application/xml", "text/xml")
}

// WantsHTML reports whether the Accept header explicitly requests HTML.
func (c *Context) WantsHTML() bool {
	return c.acceptsMedia("text/html", "application/xhtml+xml")
}

// WantsText reports whether the Accept header requests plain text.
func (c *Context) WantsText() bool {
	return c.acceptsMedia("text/plain")
}

func (c *Context) collectQueryValues() url.Values {
	vals := make(url.Values)
	if c.transport == nil {
		return vals
	}
	c.transport.VisitQuery(func(k, v string) {
		vals.Add(k, v)
	})
	return vals
}

func (c *Context) collectFormValues() url.Values {
	vals := c.collectQueryValues()
	if c.transport == nil {
		return vals
	}
	ct := strings.ToLower(c.Header("Content-Type"))
	if strings.Contains(ct, "multipart/form-data") {
		if mf, err := c.transport.MultipartForm(); err == nil && mf != nil {
			for k, vs := range mf.Value {
				for _, v := range vs {
					vals.Add(k, v)
				}
			}
		}
		return vals
	}
	c.transport.VisitPostArgs(func(k, v string) {
		vals.Add(k, v)
	})
	return vals
}

// Bind decodes the request body (JSON or form) based on Content-Type and validates dst.
func (c *Context) Bind(dst any) error {
	if c.transport == nil {
		return BadRequest("request is nil")
	}
	ct := strings.ToLower(c.Header("Content-Type"))
	if strings.Contains(ct, "application/x-www-form-urlencoded") || strings.Contains(ct, "multipart/form-data") {
		return c.BindForm(dst)
	}
	return c.BindJSON(dst)
}

// BindJSON decodes the JSON request body into dst, enforcing MaxBodyBytes when configured.
func (c *Context) BindJSON(dst any) error {
	if c.transport == nil {
		return BadRequest("request body is empty")
	}
	body := c.transport.PostBody()
	if c.maxBodyBytes > 0 && int64(len(body)) > c.maxBodyBytes {
		return NewError(http.StatusRequestEntityTooLarge, "request body too large")
	}
	if len(body) == 0 {
		return BadRequest("invalid json body", io.EOF)
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return BadRequest("invalid json body", err)
	}
	return c.Validate(dst)
}

// BindForm parses URL-encoded or multipart form data into the destination struct.
func (c *Context) BindForm(dst any) error {
	if c.transport == nil {
		return BadRequest("request is nil")
	}
	if err := mapValuesToStruct(c.collectFormValues(), dst, "form"); err != nil {
		return err
	}
	return c.Validate(dst)
}

// BindQuery parses URL query parameters into the destination struct.
func (c *Context) BindQuery(dst any) error {
	if c.transport == nil {
		return BadRequest("nil request URL")
	}
	if err := mapValuesToStruct(c.collectQueryValues(), dst, "query"); err != nil {
		return err
	}
	return c.Validate(dst)
}

// BindInput binds `default`, request body (JSON/form when non-empty), `query`, `header`, and `path` struct tags into dst, then validates dst.
func (c *Context) BindInput(dst any) error {
	if c.transport == nil {
		return BadRequest("request is nil")
	}
	elem, err := structTarget(dst)
	if err != nil {
		return err
	}

	if err := applyDefaultsToStruct(elem); err != nil {
		return err
	}

	ct := strings.ToLower(c.Header("Content-Type"))
	body := c.transport.PostBody()
	switch {
	case strings.Contains(ct, "application/x-www-form-urlencoded"), strings.Contains(ct, "multipart/form-data"):
		if err := bindTaggedSource(elem, "form", c.collectFormValues()); err != nil {
			return err
		}
	case len(body) > 0 || strings.Contains(ct, "application/json"):
		if err := c.decodeJSONNoValidate(dst); err != nil {
			return err
		}
	}

	if err := bindTaggedSource(elem, "query", c.collectQueryValues()); err != nil {
		return err
	}
	if err := bindHeadersToStruct(elem, c); err != nil {
		return err
	}
	if err := bindPathToStruct(elem, c); err != nil {
		return err
	}

	return c.Validate(dst)
}

func (c *Context) decodeJSONNoValidate(dst any) error {
	body := c.transport.PostBody()
	if c.maxBodyBytes > 0 && int64(len(body)) > c.maxBodyBytes {
		return NewError(http.StatusRequestEntityTooLarge, "request body too large")
	}
	if len(body) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return BadRequest("invalid json body", err)
	}
	return nil
}

// Authorizer defines an optional pre-validation authorization hook for request DTOs.
type Authorizer interface {
	Authorize(ctx stdctx.Context) error
}

// Validate executes authorization (if implemented) and validation on the destination.
func (c *Context) Validate(v any) error {
	if authz, ok := v.(Authorizer); ok {
		if err := authz.Authorize(c.Context()); err != nil {
			return err
		}
	}
	if val, ok := v.(Validator); ok {
		return val.Validate()
	}
	if val, ok := v.(interface{ Validate(v any) error }); ok {
		return val.Validate(v)
	}
	if c != nil && c.app != nil && c.app.structValidator != nil {
		return c.app.structValidator(v)
	}
	return nil
}

func structTarget(dst any) (reflect.Value, error) {
	val := reflect.ValueOf(dst)
	if val.Kind() != reflect.Pointer || val.IsNil() {
		return reflect.Value{}, ErrUnsupportedBindingTarget
	}
	elem := val.Elem()
	if elem.Kind() != reflect.Struct {
		return reflect.Value{}, ErrUnsupportedBindingTarget
	}
	return elem, nil
}

func mapValuesToStruct(values url.Values, dst any, tagKey string) error {
	elem, err := structTarget(dst)
	if err != nil {
		return err
	}
	return bindTaggedSource(elem, tagKey, values)
}

func walkStructFields(elem reflect.Value, fn func(sf reflect.StructField, fv reflect.Value) error) error {
	typ := elem.Type()
	for i := 0; i < elem.NumField(); i++ {
		fv := elem.Field(i)
		if !fv.CanSet() {
			continue
		}
		sf := typ.Field(i)
		if sf.Anonymous && fv.Kind() == reflect.Struct {
			if err := walkStructFields(fv, fn); err != nil {
				return err
			}
			continue
		}
		if err := fn(sf, fv); err != nil {
			return err
		}
	}
	return nil
}

func applyDefaultsToStruct(elem reflect.Value) error {
	return walkStructFields(elem, func(sf reflect.StructField, fv reflect.Value) error {
		if def, ok := sf.Tag.Lookup("default"); ok && fv.IsZero() {
			if err := setFieldValues(fv, []string{def}); err != nil {
				return fmt.Errorf("core: default %s: %w", sf.Name, err)
			}
		}
		return nil
	})
}

func bindTaggedSource(elem reflect.Value, tagKey string, values url.Values) error {
	return walkStructFields(elem, func(sf reflect.StructField, fv reflect.Value) error {
		tag := sf.Tag.Get(tagKey)
		if tag == "-" {
			return nil
		}
		// Only auto-fallback to lowercased field name for explicit BindForm/BindQuery/BindInput
		if tag == "" {
			if tagKey == "query" || tagKey == "form" {
				// Avoid accidentally overwriting path/header fields when BindInput calls query/form
				if sf.Tag.Get("path") != "" || sf.Tag.Get("header") != "" {
					return nil
				}
				tag = strings.ToLower(sf.Name)
			} else {
				return nil
			}
		}

		fieldName := strings.Split(tag, ",")[0]
		if vals, exists := values[fieldName]; exists && len(vals) > 0 {
			if err := setFieldValues(fv, vals); err != nil {
				return fmt.Errorf("core: field %s: %w", sf.Name, err)
			}
		}
		return nil
	})
}

func bindHeadersToStruct(elem reflect.Value, c *Context) error {
	return walkStructFields(elem, func(sf reflect.StructField, fv reflect.Value) error {
		if tag := sf.Tag.Get("header"); tag != "" && tag != "-" {
			if val := c.Header(strings.Split(tag, ",")[0]); val != "" {
				if err := setFieldValues(fv, []string{val}); err != nil {
					return fmt.Errorf("core: header %s: %w", sf.Name, err)
				}
			}
		}
		return nil
	})
}

func bindPathToStruct(elem reflect.Value, c *Context) error {
	return walkStructFields(elem, func(sf reflect.StructField, fv reflect.Value) error {
		if tag := sf.Tag.Get("path"); tag != "" && tag != "-" {
			if val := c.Param(strings.Split(tag, ",")[0]); val != "" {
				if err := setFieldValues(fv, []string{val}); err != nil {
					return fmt.Errorf("core: path %s: %w", sf.Name, err)
				}
			}
		}
		return nil
	})
}

func splitMultiValues(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		for _, part := range strings.Split(entry, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

func setFieldValues(field reflect.Value, vals []string) error {
	if len(vals) == 0 {
		return nil
	}
	if field.Kind() == reflect.Pointer {
		ptr := reflect.New(field.Type().Elem())
		if err := setFieldValues(ptr.Elem(), vals); err != nil {
			return err
		}
		field.Set(ptr)
		return nil
	}
	if field.Kind() == reflect.Slice {
		parts := splitMultiValues(vals)
		sliceVal := reflect.MakeSlice(field.Type(), len(parts), len(parts))
		for i, p := range parts {
			if err := setFieldValue(sliceVal.Index(i), p); err != nil {
				return err
			}
		}
		field.Set(sliceVal)
		return nil
	}
	return setFieldValue(field, vals[0])
}

func setFieldValue(field reflect.Value, raw string) error {
	if field.Type() == reflect.TypeOf(time.Duration(0)) {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return err
		}
		field.SetInt(int64(d))
		return nil
	}
	if field.Type() == reflect.TypeOf(time.Time{}) {
		for _, layout := range []string{time.RFC3339, "2006-01-02"} {
			if tm, err := time.Parse(layout, raw); err == nil {
				field.Set(reflect.ValueOf(tm))
				return nil
			}
		}
		return fmt.Errorf("invalid time %q (expected RFC3339 or YYYY-MM-DD)", raw)
	}

	switch field.Kind() {
	case reflect.String:
		field.SetString(raw)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		i, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return err
		}
		field.SetInt(i)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		u, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return err
		}
		field.SetUint(u)
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return err
		}
		field.SetBool(b)
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return err
		}
		field.SetFloat(f)
	default:
		return fmt.Errorf("core: unsupported target type %s", field.Type())
	}
	return nil
}
