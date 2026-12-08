package store

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/repository"
	"github.com/ishubhamsingh2e/bourbon/framework/storage"
	"github.com/ishubhamsingh2e/bourbon/framework/validation"
)

// AdminHandler handles product catalog administration and localfs image uploads.
type AdminHandler struct {
	catalog *CatalogHandler
	storage storage.Storage
	auth    *Auth
}

// NewAdminHandler constructs an AdminHandler.
func NewAdminHandler(catalog *CatalogHandler, store storage.Storage, auth *Auth) *AdminHandler {
	return &AdminHandler{catalog: catalog, storage: store, auth: auth}
}

var productSchema = validation.New().
	Field("name", validation.Required(), validation.MinLength(2), validation.MaxLength(160))

// Index lists all products for management.
func (h *AdminHandler) Index(c *core.Context) error {
	products, err := repository.Query[Product]().OrderBy("created_at", "DESC").Get(c.Context())
	if err != nil {
		return err
	}
	data := baseViewData(c, h.auth, "Admin Products - Bourbon Shop")
	data["Products"] = products
	return c.View(http.StatusOK, "admin/index.html", data)
}

// NewProductPage renders the new product + image upload form.
func (h *AdminHandler) NewProductPage(c *core.Context) error {
	return c.View(http.StatusOK, "admin/new_product.html", baseViewData(c, h.auth, "Add Product - Admin"))
}

// CreateProduct validates form inputs, stores an optional uploaded image on local disk via storage/localfs, and busts memcache.
func (h *AdminHandler) CreateProduct(c *core.Context) error {
	name := strings.TrimSpace(c.FormValue("name"))
	description := strings.TrimSpace(c.FormValue("description"))
	category := c.FormDefault("category", "general")
	priceCents := c.FormInt("price_cents", 0)
	stock := c.FormInt("stock", 0)

	if err := productSchema.Validate(map[string]any{"name": name}); err != nil || priceCents <= 0 {
		data := baseViewData(c, h.auth, "Add Product - Admin")
		data["Error"] = "Provide a product name (2+ chars) and positive price in cents."
		return c.View(http.StatusUnprocessableEntity, "admin/new_product.html", data)
	}

	id := newID()
	imageURL, err := h.saveUploadedImage(c, id)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	product := Product{
		ID:          id,
		Name:        name,
		Description: description,
		Category:    category,
		PriceCents:  priceCents,
		Stock:       stock,
		ImageURL:    imageURL,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := repository.Create(c.Context(), &product); err != nil {
		return err
	}

	h.catalog.InvalidateProduct(c.Context(), product.ID)
	return c.Redirect(http.StatusSeeOther, "/admin/products")
}

// EditProductPage renders the product edit form.
func (h *AdminHandler) EditProductPage(c *core.Context) error {
	product, err := repository.Find[Product](c.Context(), c.Param("id"))
	if err != nil {
		return err
	}
	data := baseViewData(c, h.auth, "Edit "+product.Name)
	data["Product"] = product
	return c.View(http.StatusOK, "admin/edit_product.html", data)
}

// UpdateProduct updates product details/image on disk and invalidates cache.
func (h *AdminHandler) UpdateProduct(c *core.Context) error {
	id := c.Param("id")
	product, err := repository.Find[Product](c.Context(), id)
	if err != nil {
		return err
	}

	name := strings.TrimSpace(c.FormValue("name"))
	description := strings.TrimSpace(c.FormValue("description"))
	category := c.FormDefault("category", "general")
	priceCents := c.FormInt("price_cents", product.PriceCents)
	stock := c.FormInt("stock", product.Stock)

	if err := productSchema.Validate(map[string]any{"name": name}); err != nil || priceCents <= 0 {
		data := baseViewData(c, h.auth, "Edit Product")
		data["Error"] = "Provide a product name and positive price in cents."
		data["Product"] = product
		return c.View(http.StatusUnprocessableEntity, "admin/edit_product.html", data)
	}

	patch := map[string]any{
		"name":        name,
		"description": description,
		"category":    category,
		"price_cents": priceCents,
		"stock":       stock,
		"updated_at":  time.Now().UTC(),
	}

	if imageURL, uploadErr := h.saveUploadedImage(c, id); uploadErr != nil {
		return uploadErr
	} else if imageURL != "" {
		patch["image_url"] = imageURL
	}

	if err := repository.Patch[Product](c.Context(), id, patch); err != nil {
		return err
	}

	h.catalog.InvalidateProduct(c.Context(), id)
	return c.Redirect(http.StatusSeeOther, "/admin/products")
}

// DeleteProduct deletes a product and invalidates cache.
func (h *AdminHandler) DeleteProduct(c *core.Context) error {
	id := c.Param("id")
	if err := repository.Delete[Product](c.Context(), id); err != nil {
		return err
	}
	h.catalog.InvalidateProduct(c.Context(), id)
	return c.Redirect(http.StatusSeeOther, "/admin/products")
}

func (h *AdminHandler) saveUploadedImage(c *core.Context, productID string) (string, error) {
	fh, err := c.FormFile("image")
	if err != nil || fh == nil || fh.Filename == "" {
		return "", nil
	}
	f, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()

	ext := strings.ToLower(filepath.Ext(filepath.Base(fh.Filename)))
	if ext == "" {
		ext = ".bin"
	}
	relPath := fmt.Sprintf("products/%s%s", productID, ext)
	if err := h.storage.Put(c.Context(), relPath, f); err != nil {
		return "", err
	}
	return h.storage.URL(c.Context(), relPath)
}
