// Package view defines view rendering abstractions and interfaces.
package view

import "io"

// Renderer defines the contract for rendering named templates/views with data to an output stream.
type Renderer interface {
	Render(w io.Writer, name string, data any) error
}

// LayoutRenderer optionally extends Renderer with layout wrapping and existence lookup.
type LayoutRenderer interface {
	Renderer
	HasTemplate(name string) bool
	RenderWithLayout(w io.Writer, layout, name string, data any) error
}

// StringRenderer optionally extends Renderer to return rendered output as a string (e.g. for emails or partials).
type StringRenderer interface {
	Renderer
	RenderString(name string, data any) (string, error)
}
