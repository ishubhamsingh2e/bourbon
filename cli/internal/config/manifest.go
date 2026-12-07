// Package config provides project manifest (bourbon.yaml) parsing and conventions.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ProjectConfig describes project metadata.
type ProjectConfig struct {
	Name       string `json:"name"`
	Profile    string `json:"profile"`
	Structure  string `json:"structure"`
	GoModule   string `json:"go_module"`
	Entrypoint string `json:"entrypoint,omitempty"`
	MigrateCmd string `json:"migrate_cmd,omitempty"`
}

// PathsConfig describes project file layout paths and optional per-component path templates.
type PathsConfig struct {
	SourceDir     string            `json:"source_dir"`
	MigrationsDir string            `json:"migrations_dir"`
	Overrides     map[string]string `json:"overrides,omitempty"`
}

// Manifest represents the minimal bourbon.yaml configuration file.
type Manifest struct {
	Version string        `json:"version"`
	Project ProjectConfig `json:"project"`
	Paths   PathsConfig   `json:"paths"`
}

// DefaultManifest constructs a Manifest with convention-over-configuration defaults.
func DefaultManifest(name, module, profile, structure string) *Manifest {
	if profile == "" {
		profile = "fullstack"
	}
	if structure == "" {
		structure = "feature"
	}
	if module == "" {
		module = name
	}

	srcDir := "internal/modules"
	switch structure {
	case "layered":
		srcDir = "controllers"
	case "hexagonal":
		srcDir = "internal/adapters/http"
	case "minimal":
		srcDir = "internal"
	}

	return &Manifest{
		Version: "1",
		Project: ProjectConfig{
			Name:      name,
			Profile:   profile,
			Structure: structure,
			GoModule:  module,
		},
		Paths: PathsConfig{
			SourceDir:     srcDir,
			MigrationsDir: "db/migrations",
			Overrides:     make(map[string]string),
		},
	}
}

// ParseSimpleYAML parses key-value YAML format without external dependencies.
func ParseSimpleYAML(data []byte) (*Manifest, error) {
	m := DefaultManifest("unnamed", "unnamed", "fullstack", "feature")

	lines := strings.Split(string(data), "\n")
	var section string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))

		if strings.HasSuffix(trimmed, ":") {
			if indent == 0 {
				section = strings.TrimSuffix(trimmed, ":")
			}
			continue
		}

		parts := strings.SplitN(trimmed, ":", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		val := strings.Trim(strings.TrimSpace(parts[1]), `"'`)

		if indent == 0 && key == "version" {
			m.Version = val
			continue
		}

		switch section {
		case "project":
			switch key {
			case "name":
				m.Project.Name = val
			case "profile", "preset":
				m.Project.Profile = val
			case "structure":
				m.Project.Structure = val
			case "go_module":
				m.Project.GoModule = val
			case "entrypoint":
				m.Project.Entrypoint = val
			case "migrate_cmd":
				m.Project.MigrateCmd = val
			}
		case "paths":
			switch key {
			case "source_dir":
				m.Paths.SourceDir = val
			case "migrations_dir", "migrations":
				m.Paths.MigrationsDir = val
			default:
				if m.Paths.Overrides == nil {
					m.Paths.Overrides = make(map[string]string)
				}
				m.Paths.Overrides[key] = val
			}
		}
	}

	if m.Project.Name == "" || m.Project.Name == "unnamed" {
		return nil, errors.New("config: manifest missing project name")
	}

	return m, nil
}

// LoadManifest reads and parses a bourbon.yaml manifest file.
func LoadManifest(filePath string) (*Manifest, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("config: failed reading manifest '%s': %w", filePath, err)
	}

	return ParseSimpleYAML(data)
}

// InferManifest inspects a Go project directory and builds a best-effort Manifest.
func InferManifest(dir string) *Manifest {
	modName := readGoModule(filepath.Join(dir, "go.mod"))
	if modName == "" {
		modName = filepath.Base(dir)
	}

	structType := "feature"
	switch {
	case dirExists(filepath.Join(dir, "internal", "modules")):
		structType = "feature"
	case dirExists(filepath.Join(dir, "internal", "domain")):
		structType = "hexagonal"
	case dirExists(filepath.Join(dir, "controllers")) || dirExists(filepath.Join(dir, "internal", "controllers")):
		structType = "layered"
	case !dirExists(filepath.Join(dir, "config")) && !dirExists(filepath.Join(dir, "internal", "config")):
		structType = "minimal"
	}

	m := DefaultManifest(filepath.Base(dir), modName, "fullstack", structType)
	if dirExists(filepath.Join(dir, "internal", "controllers")) && structType == "layered" {
		m.Paths.SourceDir = "internal/controllers"
	}

	m.Project.Entrypoint = detectEntrypoint(dir)
	m.Paths.MigrationsDir = detectMigrationsDir(dir)
	if fileExists(filepath.Join(dir, "cmd", "migrate", "main.go")) {
		m.Project.MigrateCmd = "./cmd/migrate"
	}
	return m
}

func readGoModule(goModPath string) string {
	data, err := os.ReadFile(goModPath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module"))
		}
	}
	return ""
}

func detectEntrypoint(dir string) string {
	if fileExists(filepath.Join(dir, "main.go")) {
		return "."
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "cmd", "*", "main.go"))
	sort.Strings(matches)
	for _, match := range matches {
		if filepath.Base(filepath.Dir(match)) == "migrate" {
			continue
		}
		rel, err := filepath.Rel(dir, filepath.Dir(match))
		if err == nil {
			return "./" + filepath.ToSlash(rel)
		}
	}
	return "."
}

func detectMigrationsDir(dir string) string {
	for _, candidate := range []string{"db/migrations", "migrations", "sql/migrations", "internal/db/migrations"} {
		if dirExists(filepath.Join(dir, filepath.FromSlash(candidate))) {
			return candidate
		}
	}
	return "db/migrations"
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// FindProjectRoot locates the nearest Bourbon or Go project directory containing bourbon.yaml, standard signatures, or go.mod.
func FindProjectRoot(startDir string) (string, *Manifest, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", nil, err
	}

	for {
		manifestPath := filepath.Join(dir, "bourbon.yaml")
		if manifest, err := LoadManifest(manifestPath); err == nil {
			if manifest.Project.GoModule == "" {
				if mod := readGoModule(filepath.Join(dir, "go.mod")); mod != "" {
					manifest.Project.GoModule = mod
				}
			}
			return dir, manifest, nil
		}

		if fileExists(filepath.Join(dir, "config", "settings.go")) ||
			fileExists(filepath.Join(dir, "internal", "config", "settings.go")) ||
			fileExists(filepath.Join(dir, "go.mod")) {
			return dir, InferManifest(dir), nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return "", nil, errors.New("not in a Bourbon project directory (bourbon.yaml not found)\nRun 'bourbon new <name>' to create a project, or 'cd' into an existing Bourbon project")
}

// FormatYAML serializes the manifest into a clean, minimal bourbon.yaml format.
func (m *Manifest) FormatYAML() string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("version: \"%s\"\n\n", m.Version))

	sb.WriteString("project:\n")
	sb.WriteString(fmt.Sprintf("  name: \"%s\"\n", m.Project.Name))
	sb.WriteString(fmt.Sprintf("  profile: \"%s\"\n", m.Project.Profile))
	sb.WriteString(fmt.Sprintf("  structure: \"%s\"\n", m.Project.Structure))
	sb.WriteString(fmt.Sprintf("  go_module: \"%s\"\n", m.Project.GoModule))
	if m.Project.Entrypoint != "" {
		sb.WriteString(fmt.Sprintf("  entrypoint: \"%s\"\n", m.Project.Entrypoint))
	}
	if m.Project.MigrateCmd != "" {
		sb.WriteString(fmt.Sprintf("  migrate_cmd: \"%s\"\n", m.Project.MigrateCmd))
	}
	sb.WriteString("\n")

	sb.WriteString("paths:\n")
	sb.WriteString(fmt.Sprintf("  source_dir: \"%s\"\n", m.Paths.SourceDir))
	sb.WriteString(fmt.Sprintf("  migrations_dir: \"%s\"\n", m.Paths.MigrationsDir))

	if len(m.Paths.Overrides) > 0 {
		keys := make([]string, 0, len(m.Paths.Overrides))
		for k := range m.Paths.Overrides {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sb.WriteString(fmt.Sprintf("  %s: \"%s\"\n", k, m.Paths.Overrides[k]))
		}
	}

	return sb.String()
}
