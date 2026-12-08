package store

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/cache"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/repository"
)

const catalogCacheKey = "catalog:products"

// CatalogHandler renders cached storefront pages backed by memcache and SQLite.
type CatalogHandler struct {
	cache cache.Cache
	auth  *Auth
}

// NewCatalogHandler constructs a CatalogHandler.
func NewCatalogHandler(cache cache.Cache, auth *Auth) *CatalogHandler {
	return &CatalogHandler{cache: cache, auth: auth}
}

// InvalidateProduct removes cached catalog list and product detail entries.
func (h *CatalogHandler) InvalidateProduct(ctx context.Context, productID string) {
	_ = h.cache.Delete(ctx, catalogCacheKey)
	if productID != "" {
		_ = h.cache.Delete(ctx, "product:"+productID)
	}
}

// Index lists storefront products, serving from memcache on cache hit and populating on miss.
func (h *CatalogHandler) Index(c *core.Context) error {
	category := strings.TrimSpace(c.Query("category"))
	search := strings.ToLower(strings.TrimSpace(c.Query("q")))

	var products []Product
	var cacheHit = true
	if has, _ := h.cache.Has(c.Context(), catalogCacheKey); !has {
		cacheHit = false
	}

	if err := h.cache.Remember(c.Context(), catalogCacheKey, 5*time.Minute, &products, func() (any, error) {
		return repository.Query[Product]().OrderBy("created_at", "DESC").Get(c.Context())
	}); err != nil {
		return err
	}

	filtered := make([]Product, 0, len(products))
	for _, p := range products {
		if category != "" && !strings.EqualFold(p.Category, category) {
			continue
		}
		if search != "" && !strings.Contains(strings.ToLower(p.Name), search) && !strings.Contains(strings.ToLower(p.Description), search) {
			continue
		}
		filtered = append(filtered, p)
	}

	if cacheHit {
		c.WithHeader("X-Cache", "HIT")
	} else {
		c.WithHeader("X-Cache", "MISS")
	}

	data := baseViewData(c, h.auth, "Bourbon Shop - Catalog")
	data["Products"] = filtered
	data["Category"] = category
	data["Search"] = c.Query("q")
	data["CacheStatus"] = map[bool]string{true: "HIT", false: "MISS"}[cacheHit]
	return c.View(http.StatusOK, "catalog/index.html", data)
}

// Show displays a single cached product page.
func (h *CatalogHandler) Show(c *core.Context) error {
	id := c.Param("id")
	var product Product
	cacheKey := "product:" + id
	if err := h.cache.Remember(c.Context(), cacheKey, 5*time.Minute, &product, func() (any, error) {
		return repository.Find[Product](c.Context(), id)
	}); err != nil {
		return err
	}

	data := baseViewData(c, h.auth, product.Name+" - Bourbon Shop")
	data["Product"] = product
	return c.View(http.StatusOK, "catalog/show.html", data)
}
