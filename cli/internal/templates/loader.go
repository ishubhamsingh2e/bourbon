// Package templates embeds default Bourbon scaffolding templates and supports project-local overrides.
package templates

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed components/*.tmpl
var embeddedFS embed.FS

// Load returns the template contents for name, checking <rootDir>/.bourbon/templates/<name> before falling back to embedded defaults.
func Load(rootDir, name string) (string, error) {
	if rootDir != "" {
		overridePath := filepath.Join(rootDir, ".bourbon", "templates", name)
		if data, err := os.ReadFile(overridePath); err == nil {
			return string(data), nil
		}
	}

	data, err := embeddedFS.ReadFile("components/" + name)
	if err != nil {
		return "", fmt.Errorf("templates: failed loading %q: %w", name, err)
	}
	return string(data), nil
}
