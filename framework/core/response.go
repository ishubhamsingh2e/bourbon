package core

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ishubhamsingh2e/bourbon/framework/view"
)

const maxPooledJSONBufCap = 64 << 10 // 64 KiB

var jsonBufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 512))
	},
}

// WithHeader sets an outgoing response header and returns c for fluent chaining.
func (c *Context) WithHeader(key, value string) *Context {
	c.SetHeader(key, value)
	return c
}

var defaultPlainContentType = []byte("text/plain; charset=utf-8")

func (c *Context) ensureAutoHeaders(contentType string) {
	if c.transport == nil {
		return
	}
	if contentType != "" {
		existing := c.transport.ResponseHeader("Content-Type")
		if existing == "" || bytes.Equal([]byte(existing), defaultPlainContentType) {
			c.transport.SetHeader("Content-Type", contentType)
		}
	}
	if c.transport.ResponseHeader("X-Content-Type-Options") == "" {
		c.transport.SetHeader("X-Content-Type-Options", "nosniff")
	}
}

// JSON serializes data into JSON using a pooled buffer and sets automatic JSON/security headers.
func (c *Context) JSON(code int, data any) error {
	buf := jsonBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= maxPooledJSONBufCap {
			buf.Reset()
			jsonBufPool.Put(buf)
		}
	}()

	if err := json.NewEncoder(buf).Encode(data); err != nil {
		return err
	}

	c.ensureAutoHeaders("application/json; charset=utf-8")
	c.transport.SetStatusCode(code)
	_, err := c.transport.Write(buf.Bytes())
	return err
}

// XML serializes data into XML with the standard XML declaration and sets automatic XML headers.
func (c *Context) XML(code int, data any) error {
	body, err := xml.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	c.ensureAutoHeaders("application/xml; charset=utf-8")
	c.transport.SetStatusCode(code)
	if _, err := c.transport.WriteString(xml.Header); err != nil {
		return err
	}
	_, err = c.transport.Write(body)
	return err
}

// HTML writes a UTF-8 HTML string with automatic HTML headers.
func (c *Context) HTML(code int, htmlBody string) error {
	c.ensureAutoHeaders("text/html; charset=utf-8")
	c.transport.SetStatusCode(code)
	_, err := c.transport.WriteString(htmlBody)
	return err
}

func (c *Context) mergeViewData(data any) any {
	var appShared map[string]any
	if c.app != nil {
		appShared = c.app.sharedViewData
	}
	c.mu.RLock()
	reqShared := c.sharedView
	c.mu.RUnlock()

	if len(appShared) == 0 && len(reqShared) == 0 {
		return data
	}

	var base map[string]any
	switch m := data.(type) {
	case nil:
		base = make(map[string]any, len(appShared)+len(reqShared))
	case map[string]any:
		base = make(map[string]any, len(appShared)+len(reqShared)+len(m))
		for k, v := range appShared {
			base[k] = v
		}
		for k, v := range reqShared {
			base[k] = v
		}
		for k, v := range m {
			base[k] = v
		}
		return base
	default:
		return data
	}
	for k, v := range appShared {
		base[k] = v
	}
	for k, v := range reqShared {
		base[k] = v
	}
	return base
}

// View renders a named template using App's configured view.Renderer, setting Content-Type from template extension.
func (c *Context) View(code int, name string, data any) error {
	if c.app == nil || c.app.renderer == nil {
		return errors.New("core: no view renderer configured on App (pass core.WithRenderer)")
	}

	var buf bytes.Buffer
	if err := c.app.renderer.Render(&buf, name, c.mergeViewData(data)); err != nil {
		return err
	}

	c.ensureAutoHeaders(contentTypeForTemplate(name))
	c.transport.SetStatusCode(code)
	_, err := c.transport.Write(buf.Bytes())
	return err
}

// ViewLayout renders name wrapped inside layout using App's configured view.LayoutRenderer.
func (c *Context) ViewLayout(code int, layout, name string, data any) error {
	if c.app == nil || c.app.renderer == nil {
		return errors.New("core: no view renderer configured on App (pass core.WithRenderer)")
	}
	lr, ok := c.app.renderer.(view.LayoutRenderer)
	if !ok {
		return c.View(code, name, data)
	}

	var buf bytes.Buffer
	if err := lr.RenderWithLayout(&buf, layout, name, c.mergeViewData(data)); err != nil {
		return err
	}

	c.ensureAutoHeaders(contentTypeForTemplate(name))
	c.transport.SetStatusCode(code)
	_, err := c.transport.Write(buf.Bytes())
	return err
}

func (c *Context) canRender(name string) bool {
	if c.app == nil || c.app.renderer == nil || name == "" {
		return false
	}
	if lr, ok := c.app.renderer.(view.LayoutRenderer); ok {
		return lr.HasTemplate(name)
	}
	return true
}

// Respond automatically negotiates JSON, XML, HTML template, or plain text from Accept header or `?format=`,
// setting Content-Type, Vary: Accept, X-Content-Type-Options, and App default headers automatically.
func (c *Context) Respond(code int, data any, templateName ...string) error {
	if c.transport != nil && c.transport.ResponseHeader("Vary") == "" {
		c.SetHeader("Vary", "Accept")
	}

	format := strings.ToLower(c.Query("format"))
	if format == "xml" || (format == "" && c.WantsXML() && !c.WantsHTML()) {
		if len(templateName) > 0 && strings.EqualFold(path.Ext(templateName[0]), ".xml") && c.canRender(templateName[0]) {
			return c.View(code, templateName[0], data)
		}
		return c.XML(code, data)
	}

	if format == "html" || (format == "" && c.WantsHTML() && !c.WantsJSON()) {
		if len(templateName) > 0 && c.canRender(templateName[0]) {
			return c.View(code, templateName[0], data)
		}
		if s, ok := data.(string); ok {
			return c.HTML(code, s)
		}
	}

	if format == "text" || (format == "" && c.WantsText() && !c.WantsJSON() && !c.WantsHTML()) {
		return c.Text(code, fmt.Sprint(data))
	}

	return c.JSON(code, data)
}

// Text writes a plain UTF-8 string with the given status code.
func (c *Context) Text(code int, body string) error {
	c.ensureAutoHeaders("text/plain; charset=utf-8")
	c.transport.SetStatusCode(code)
	_, err := c.transport.WriteString(body)
	return err
}

// String formats a string and writes it with the given status code.
func (c *Context) String(code int, format string, values ...any) error {
	c.ensureAutoHeaders("text/plain; charset=utf-8")
	c.transport.SetStatusCode(code)
	if len(values) > 0 {
		_, err := fmt.Fprintf(c.transport, format, values...)
		return err
	}
	_, err := c.transport.WriteString(format)
	return err
}

// Blob writes raw bytes with the specified content type.
func (c *Context) Blob(code int, contentType string, b []byte) error {
	c.ensureAutoHeaders(contentType)
	c.transport.SetStatusCode(code)
	_, err := c.transport.Write(b)
	return err
}

// Stream streams data from an io.Reader to the client.
func (c *Context) Stream(code int, contentType string, r io.Reader) error {
	c.ensureAutoHeaders(contentType)
	c.transport.SetStatusCode(code)
	_, err := io.Copy(c.transport, r)
	return err
}

// File serves a local file over HTTP with automatic headers.
func (c *Context) File(filePath string) error {
	c.ensureAutoHeaders("")
	return c.transport.ServeFile(filePath)
}

// Download sends a file as a downloadable attachment with Content-Disposition set automatically.
func (c *Context) Download(filePath, filename string) error {
	if filename == "" {
		filename = filepath.Base(filePath)
	}
	safeName := strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(filename)
	c.SetHeader("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	return c.File(filePath)
}

// StorageFile streams key from App's configured storage.Storage with MIME type inferred from key extension.
func (c *Context) StorageFile(key string) error {
	if c.app == nil || c.app.storage == nil {
		return errors.New("core: no storage backend configured on App (pass core.WithStorage)")
	}
	rc, err := c.app.storage.Get(c.Context(), key)
	if err != nil {
		return NotFound("file not found", err)
	}
	defer func() { _ = rc.Close() }()

	ct := mime.TypeByExtension(path.Ext(key))
	if ct == "" {
		ct = "application/octet-stream"
	}
	return c.Stream(http.StatusOK, ct, rc)
}

// DownloadStorage streams key from App's configured storage.Storage as a downloadable attachment.
func (c *Context) DownloadStorage(key, filename string) error {
	if filename == "" {
		filename = path.Base(key)
	}
	safeName := strings.NewReplacer(`"`, "", "\r", "", "\n", "").Replace(filename)
	c.SetHeader("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	return c.StorageFile(key)
}

// Redirect performs an HTTP redirect to the specified URL.
func (c *Context) Redirect(code int, url string) error {
	if code < http.StatusMultipleChoices || code > http.StatusPermanentRedirect {
		return fmt.Errorf("core: invalid redirect status code: %d", code)
	}
	c.transport.Redirect(url, code)
	return nil
}

// NoContent writes the status code with no response body.
func (c *Context) NoContent(code int) error {
	c.transport.SetStatusCode(code)
	if flusher, ok := c.transport.(interface{ FlushStatus() }); ok {
		flusher.FlushStatus()
	}
	return nil
}

func contentTypeForTemplate(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".xml", ".rss", ".atom":
		return "application/xml; charset=utf-8"
	case ".svg":
		return "image/svg+xml; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	default:
		return "text/html; charset=utf-8"
	}
}
