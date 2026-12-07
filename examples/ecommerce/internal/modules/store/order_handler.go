package store

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"ecommerce/internal/platform"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/database"
	"github.com/ishubhamsingh2e/bourbon/framework/repository"
)

// CartLine pairs a Product with the session-stored quantity.
type CartLine struct {
	Product  Product
	Quantity int
	Subtotal string
}

// OrderHandler manages the session cart, transactional checkout, and order history.
type OrderHandler struct {
	plat    *platform.Container
	catalog *CatalogHandler
}

// NewOrderHandler constructs an OrderHandler.
func NewOrderHandler(plat *platform.Container, catalog *CatalogHandler) *OrderHandler {
	return &OrderHandler{plat: plat, catalog: catalog}
}

// ViewCart renders active session cart lines and checkout button.
func (h *OrderHandler) ViewCart(c *core.Context) error {
	cart := loadCart(c)
	lines, totalCents, err := h.hydrateCart(c.Context(), cart)
	if err != nil {
		return err
	}
	data := baseViewData(c, h.plat, "Your Cart - Bourbon Shop")
	data["Lines"] = lines
	data["Total"] = fmt.Sprintf("$%.2f", float64(totalCents)/100.0)
	return c.View(http.StatusOK, "cart/index.html", data)
}

// AddToCart increments quantity of a product inside the HTTP session.
func (h *OrderHandler) AddToCart(c *core.Context) error {
	productID := c.FormValue("product_id")
	qty := c.FormInt("quantity", 1)
	if qty < 1 {
		qty = 1
	}

	if _, err := repository.Find[Product](c.Context(), productID); err != nil {
		return err
	}

	cart := loadCart(c)
	cart[productID] += qty
	saveCart(c, cart)
	return c.Redirect(http.StatusSeeOther, "/cart")
}

// RemoveFromCart removes a product line from the session cart.
func (h *OrderHandler) RemoveFromCart(c *core.Context) error {
	productID := c.Param("id")
	cart := loadCart(c)
	delete(cart, productID)
	saveCart(c, cart)
	return c.Redirect(http.StatusSeeOther, "/cart")
}

// Checkout converts the session cart into a persisted Order inside database.InTx.
func (h *OrderHandler) Checkout(c *core.Context) error {
	principal, _ := auth.PrincipalFromContext(c.Context())
	cart := loadCart(c)
	if len(cart) == 0 {
		return c.Redirect(http.StatusSeeOther, "/cart")
	}

	var touchedProducts []string
	err := database.InTx(c.Context(), h.plat.DB, func(txCtx context.Context) error {
		now := time.Now().UTC()
		orderID := newID()
		totalCents := 0
		var items []OrderItem

		for pid, qty := range cart {
			if qty <= 0 {
				continue
			}
			prod, err := repository.Find[Product](txCtx, pid)
			if err != nil {
				return err
			}
			if prod.Stock < qty {
				return core.BadRequest("Insufficient stock for " + prod.Name)
			}
			if err := repository.Patch[Product](txCtx, pid, map[string]any{
				"stock":      prod.Stock - qty,
				"updated_at": now,
			}); err != nil {
				return err
			}
			touchedProducts = append(touchedProducts, pid)
			totalCents += prod.PriceCents * qty
			items = append(items, OrderItem{
				ID:             newID(),
				OrderID:        orderID,
				ProductID:      pid,
				ProductName:    prod.Name,
				Quantity:       qty,
				UnitPriceCents: prod.PriceCents,
			})
		}

		if len(items) == 0 {
			return core.BadRequest("Cart is empty")
		}

		order := Order{
			ID:         orderID,
			UserID:     principal.ID,
			TotalCents: totalCents,
			Status:     "confirmed",
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		if err := repository.Create(txCtx, &order); err != nil {
			return err
		}
		for i := range items {
			if err := repository.Create(txCtx, &items[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		lines, totalCents, _ := h.hydrateCart(c.Context(), cart)
		data := baseViewData(c, h.plat, "Your Cart - Bourbon Shop")
		data["Lines"] = lines
		data["Total"] = fmt.Sprintf("$%.2f", float64(totalCents)/100.0)
		data["Error"] = err.Error()
		return c.View(http.StatusUnprocessableEntity, "cart/index.html", data)
	}

	for _, pid := range touchedProducts {
		h.catalog.InvalidateProduct(c.Context(), pid)
	}
	saveCart(c, map[string]int{})
	return c.Redirect(http.StatusSeeOther, "/orders")
}

// OrdersPage displays the current user's orders with batched eager-loaded Items.
func (h *OrderHandler) OrdersPage(c *core.Context) error {
	principal, _ := auth.PrincipalFromContext(c.Context())
	orders, err := repository.Query[Order]().
		WhereEq("user_id", principal.ID).
		OrderBy("created_at", "DESC").
		With("Items").
		Get(c.Context())
	if err != nil {
		return err
	}

	data := baseViewData(c, h.plat, "My Orders - Bourbon Shop")
	data["Orders"] = orders
	return c.View(http.StatusOK, "orders/index.html", data)
}

func (h *OrderHandler) hydrateCart(ctx context.Context, cart map[string]int) ([]CartLine, int, error) {
	var lines []CartLine
	totalCents := 0
	for pid, qty := range cart {
		if qty <= 0 {
			continue
		}
		prod, err := repository.Find[Product](ctx, pid)
		if err != nil {
			continue
		}
		sub := prod.PriceCents * qty
		totalCents += sub
		lines = append(lines, CartLine{
			Product:  *prod,
			Quantity: qty,
			Subtotal: fmt.Sprintf("$%.2f", float64(sub)/100.0),
		})
	}
	return lines, totalCents, nil
}
