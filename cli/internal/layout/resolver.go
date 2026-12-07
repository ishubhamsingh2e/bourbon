// Package layout resolves component file paths, Go package names, and cross-package imports for any project structure.
package layout

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
	"github.com/ishubhamsingh2e/bourbon/cli/internal/generator"
)

// TypeRef describes how a template should reference a sibling component (same-package vs imported).
type TypeRef struct {
	Import    string
	Package   string
	Qualifier string
}

// Target holds resolved filesystem, package, naming, and import metadata for a generated component.
type Target struct {
	Kind       string
	RelPath    string
	AbsPath    string
	Dir        string
	Package    string
	Module     string
	Name       string
	Snake      string
	Pascal     string
	Camel      string
	Plural     string
	Imports    []string
	ModelRef   TypeRef
	RepoRef    TypeRef
	ServiceRef TypeRef
	CtrlRef    TypeRef
}

// Resolve computes target path, package name, and cross-package import metadata for kind and rawName.
func Resolve(rootDir string, m *config.Manifest, kind, rawName, toOverride, pkgOverride string) Target {
	eng := generator.New()
	snake := eng.RenderString("snake", rawName)
	pascal := eng.RenderString("pascal", rawName)
	camel := eng.RenderString("camel", rawName)
	plural := eng.RenderString("plural", snake)

	if m == nil {
		m = config.DefaultManifest(filepath.Base(rootDir), filepath.Base(rootDir), "fullstack", "feature")
	}
	module := m.Project.GoModule
	if module == "" {
		module = "app"
	}

	relPath := resolveRelPath(rootDir, m, kind, snake, pascal, plural, toOverride)
	absPath := filepath.Join(rootDir, relPath)
	relDir := filepath.ToSlash(filepath.Dir(relPath))
	if relDir == "." {
		relDir = ""
	}

	pkg := pkgOverride
	if pkg == "" {
		pkg = detectPackageName(filepath.Dir(absPath), relDir, kind)
	}

	t := Target{
		Kind:    kind,
		RelPath: relPath,
		AbsPath: absPath,
		Dir:     relDir,
		Package: pkg,
		Module:  module,
		Name:    rawName,
		Snake:   snake,
		Pascal:  pascal,
		Camel:   camel,
		Plural:  plural,
	}

	modelRel := resolveRelPath(rootDir, m, "model", snake, pascal, plural, "")
	repoRel := resolveRelPath(rootDir, m, "repository", snake, pascal, plural, "")
	svcRel := resolveRelPath(rootDir, m, "service", snake, pascal, plural, "")
	ctrlRel := resolveRelPath(rootDir, m, "controller", snake, pascal, plural, "")

	t.ModelRef = makeTypeRef(rootDir, module, relDir, modelRel, "model")
	t.RepoRef = makeTypeRef(rootDir, module, relDir, repoRel, "repository")
	t.ServiceRef = makeTypeRef(rootDir, module, relDir, svcRel, "service")
	t.CtrlRef = makeTypeRef(rootDir, module, relDir, ctrlRel, "controller")

	t.Imports = collectImports(kind, t)
	return t
}

func makeTypeRef(rootDir, module, currentRelDir, targetRelPath, targetKind string) TypeRef {
	targetDir := filepath.ToSlash(filepath.Dir(targetRelPath))
	if targetDir == "." {
		targetDir = ""
	}
	if targetDir == currentRelDir {
		return TypeRef{}
	}

	targetPkg := detectPackageName(filepath.Join(rootDir, filepath.FromSlash(targetDir)), targetDir, targetKind)
	imp := module
	if targetDir != "" {
		imp = module + "/" + targetDir
	}
	return TypeRef{
		Import:    imp,
		Package:   targetPkg,
		Qualifier: targetPkg + ".",
	}
}

func collectImports(kind string, t Target) []string {
	seen := make(map[string]struct{})
	add := func(ref TypeRef) {
		if ref.Import != "" {
			seen[ref.Import] = struct{}{}
		}
	}

	switch kind {
	case "repository":
		add(t.ModelRef)
	case "service":
		add(t.ModelRef)
		add(t.RepoRef)
	case "controller":
		add(t.ModelRef)
		add(t.ServiceRef)
	case "routes":
		add(t.CtrlRef)
		add(t.ServiceRef)
	case "test":
		add(t.ServiceRef)
		add(t.RepoRef)
	}

	out := make([]string, 0, len(seen))
	for imp := range seen {
		out = append(out, imp)
	}
	sort.Strings(out)
	return out
}

func resolveRelPath(rootDir string, m *config.Manifest, kind, snake, pascal, plural, toOverride string) string {
	tmpl := templateForKind(rootDir, m, kind)

	expanded := expandTokens(tmpl, m.Paths.SourceDir, snake, pascal, plural)
	if toOverride != "" {
		clean := filepath.Clean(toOverride)
		if strings.HasSuffix(clean, ".go") {
			return filepath.ToSlash(clean)
		}
		return filepath.ToSlash(filepath.Join(clean, filepath.Base(expanded)))
	}
	return filepath.ToSlash(expanded)
}

func templateForKind(rootDir string, m *config.Manifest, kind string) string {
	if m.Paths.Overrides != nil {
		if v, ok := m.Paths.Overrides[kind]; ok && strings.TrimSpace(v) != "" {
			return v
		}
		if appBase, ok := m.Paths.Overrides["app"]; ok && strings.TrimSpace(appBase) != "" {
			if sub := featureFileForKind(kind); sub != "" {
				return filepath.ToSlash(filepath.Join(appBase, sub))
			}
		}
	}

	structure := m.Project.Structure
	if structure == "" {
		structure = "feature"
	}

	srcDir := m.Paths.SourceDir
	switch structure {
	case "layered":
		if srcDir == "" {
			srcDir = "controllers"
		}
		parent := filepath.ToSlash(filepath.Dir(srcDir))
		if parent == "." || filepath.Base(srcDir) != "controllers" {
			parent = ""
		}
		joinParent := func(leaf string) string {
			if parent != "" {
				return parent + "/" + leaf
			}
			return leaf
		}
		switch kind {
		case "controller":
			return filepath.ToSlash(filepath.Join(srcDir, "{name}_controller.go"))
		case "service":
			return joinParent("services/{name}_service.go")
		case "repository":
			return joinParent("repositories/{name}_repository.go")
		case "model":
			return joinParent("models/{name}.go")
		case "routes":
			return joinParent("routes/{name}_routes.go")
		case "middleware":
			return joinParent("middleware/{name}.go")
		case "job":
			return joinParent("jobs/{name}_job.go")
		case "test":
			return "tests/{name}_test.go"
		}
	case "hexagonal":
		switch kind {
		case "model":
			return "internal/domain/{name}.go"
		case "repository":
			return "internal/ports/{name}_repository.go"
		case "service":
			return "internal/application/{name}_service.go"
		case "controller":
			return "internal/adapters/http/{name}_handler.go"
		case "routes":
			return "internal/adapters/http/{name}_routes.go"
		case "middleware":
			return "internal/adapters/http/middleware/{name}.go"
		case "job":
			return "internal/workers/{name}_job.go"
		case "test":
			return "internal/application/{name}_test.go"
		}
	case "minimal":
		if srcDir == "" {
			srcDir = "internal"
		}
		switch kind {
		case "model":
			return srcDir + "/{name}.go"
		case "repository":
			return srcDir + "/{name}_repository.go"
		case "service":
			return srcDir + "/{name}_service.go"
		case "controller":
			return srcDir + "/{name}_handler.go"
		case "routes":
			return srcDir + "/{name}_routes.go"
		case "middleware":
			return srcDir + "/{name}_middleware.go"
		case "job":
			return srcDir + "/{name}_job.go"
		case "test":
			return srcDir + "/{name}_test.go"
		}
	default: // "feature"
		if srcDir == "" {
			srcDir = "internal/modules"
		}
		switch kind {
		case "controller", "service", "repository", "model", "routes", "test":
			return filepath.ToSlash(filepath.Join(srcDir, "{name}", featureFileForKind(kind)))
		case "middleware":
			if st, err := os.Stat(filepath.Join(rootDir, "internal", "middleware")); err == nil && st.IsDir() {
				return "internal/middleware/{name}.go"
			}
			return "middleware/{name}.go"
		case "job":
			if st, err := os.Stat(filepath.Join(rootDir, "internal", "jobs")); err == nil && st.IsDir() {
				return "internal/jobs/{name}_job.go"
			}
			return "jobs/{name}_job.go"
		}
	}

	return fmt.Sprintf("{name}_%s.go", kind)
}

func featureFileForKind(kind string) string {
	switch kind {
	case "controller":
		return "controller.go"
	case "service":
		return "service.go"
	case "repository":
		return "repository.go"
	case "model":
		return "model.go"
	case "routes":
		return "routes.go"
	case "test":
		return "{name}_test.go"
	default:
		return ""
	}
}

func expandTokens(tmpl, srcDir, snake, pascal, plural string) string {
	r := strings.NewReplacer(
		"{source_dir}", filepath.ToSlash(srcDir),
		"{name}", snake,
		"{Name}", pascal,
		"{plural}", plural,
	)
	return r.Replace(tmpl)
}

func detectPackageName(absDir, relDir, kind string) string {
	entries, err := os.ReadDir(absDir)
	if err == nil {
		fset := token.NewFileSet()
		for _, ent := range entries {
			name := ent.Name()
			if ent.IsDir() || !strings.HasSuffix(name, ".go") {
				continue
			}
			if kind != "test" && strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, filepath.Join(absDir, name), nil, parser.PackageClauseOnly)
			if err == nil && f.Name != nil && f.Name.Name != "" {
				return f.Name.Name
			}
		}
	}

	if relDir == "" || relDir == "." {
		return "main"
	}
	base := filepath.Base(relDir)
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return '_'
	}, base)
	if clean == "" {
		return "app"
	}
	return clean
}
