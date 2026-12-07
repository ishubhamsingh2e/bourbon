package layout

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ishubhamsingh2e/bourbon/cli/internal/config"
)

func TestResolveFeatureVsHexagonalVsCustom(t *testing.T) {
	root := t.TempDir()

	// 1. Feature layout: sibling refs share same package (no imports)
	feat := config.DefaultManifest("shop", "github.com/acme/shop", "api", "feature")
	featCtrl := Resolve(root, feat, "controller", "Order", "", "")
	if featCtrl.RelPath != "internal/modules/order/controller.go" {
		t.Fatalf("unexpected feature controller path: %s", featCtrl.RelPath)
	}
	if featCtrl.Package != "order" {
		t.Fatalf("expected package 'order', got %q", featCtrl.Package)
	}
	if len(featCtrl.Imports) != 0 || featCtrl.ServiceRef.Qualifier != "" {
		t.Fatalf("expected same-package refs with no extra imports, got imports=%v ref=%+v", featCtrl.Imports, featCtrl.ServiceRef)
	}

	// 2. Hexagonal layout: cross-package imports generated cleanly
	hex := config.DefaultManifest("shop", "github.com/acme/shop", "api", "hexagonal")
	hexCtrl := Resolve(root, hex, "controller", "Order", "", "")
	if hexCtrl.RelPath != "internal/adapters/http/order_handler.go" {
		t.Fatalf("unexpected hexagonal controller path: %s", hexCtrl.RelPath)
	}
	if hexCtrl.ServiceRef.Import != "github.com/acme/shop/internal/application" {
		t.Fatalf("unexpected service import: %q", hexCtrl.ServiceRef.Import)
	}
	if hexCtrl.ServiceRef.Qualifier != "application." {
		t.Fatalf("unexpected service qualifier: %q", hexCtrl.ServiceRef.Qualifier)
	}
	if hexCtrl.ModelRef.Import != "github.com/acme/shop/internal/domain" {
		t.Fatalf("unexpected model import: %q", hexCtrl.ModelRef.Import)
	}

	// 3. Existing package clause respected & --to override applied
	customDir := filepath.Join(root, "pkg", "handlers")
	if err := os.MkdirAll(customDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(customDir, "health.go"), []byte("package httpapi\n"), 0644)

	customCtrl := Resolve(root, feat, "controller", "Invoice", "pkg/handlers", "")
	if customCtrl.RelPath != "pkg/handlers/controller.go" {
		t.Fatalf("unexpected --to override path: %s", customCtrl.RelPath)
	}
	if customCtrl.Package != "httpapi" {
		t.Fatalf("expected detected package 'httpapi', got %q", customCtrl.Package)
	}
}
