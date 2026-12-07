package store

import (
	"ecommerce/internal/platform"

	authbourbon "github.com/ishubhamsingh2e/bourbon/framework/auth/transport/bourbon"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

// RegisterRoutes mounts public catalog, auth, customer cart/orders, and admin management routes.
func RegisterRoutes(r router.Router[core.HandlerFunc], plat *platform.Container) {
	authH := NewAuthHandler(plat)
	catalogH := NewCatalogHandler(plat)
	adminH := NewAdminHandler(plat, catalogH)
	orderH := NewOrderHandler(plat, catalogH)

	r.Get("/", catalogH.Index)
	r.Get("/products/{id}", catalogH.Show)

	r.Get("/login", authH.LoginPage)
	r.Post("/login", authH.Login)
	r.Get("/register", authH.RegisterPage)
	r.Post("/register", authH.Register)
	r.Post("/logout", authH.Logout)

	r.Get("/cart", orderH.ViewCart)
	r.Post("/cart/add", orderH.AddToCart)
	r.Post("/cart/remove/{id}", orderH.RemoveFromCart)

	r.Group(func(authed router.Router[core.HandlerFunc]) {
		authed.Use(RequireSSRAuth(plat))
		authed.Post("/checkout", orderH.Checkout)
		authed.Get("/orders", orderH.OrdersPage)
	})

	r.Group(func(admin router.Router[core.HandlerFunc]) {
		admin.Use(
			RequireSSRAuth(plat),
			authbourbon.RequireRole("admin"),
			authbourbon.RequirePermission(plat.Authorizer, "admin:view"),
		)
		admin.Get("/admin/products", adminH.Index)
		admin.Get("/admin/products/new", adminH.NewProductPage)
		admin.Post("/admin/products", adminH.CreateProduct)
		admin.Get("/admin/products/{id}/edit", adminH.EditProductPage)
		admin.Post("/admin/products/{id}/update", adminH.UpdateProduct)
		admin.Post("/admin/products/{id}/delete", adminH.DeleteProduct)
	})
}
