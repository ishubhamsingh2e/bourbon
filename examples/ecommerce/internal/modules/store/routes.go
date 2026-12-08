package store

import (
	authbourbon "github.com/ishubhamsingh2e/bourbon/framework/auth/transport/bourbon"
	"github.com/ishubhamsingh2e/bourbon/framework/cache"
	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
	"github.com/ishubhamsingh2e/bourbon/framework/storage"
)

// RegisterRoutes mounts public catalog, auth, customer cart/orders, and admin management routes.
func RegisterRoutes(r router.Router[core.HandlerFunc], c cache.Cache, s storage.Storage, a *Auth) {
	authH := NewAuthHandler(a)
	catalogH := NewCatalogHandler(c, a)
	adminH := NewAdminHandler(catalogH, s, a)
	orderH := NewOrderHandler(catalogH, a)

	r.Handle("/", router.Methods(router.MethodHandlers{Get: catalogH.Index}))
	r.Handle("/products/{id}", router.Methods(router.MethodHandlers{Get: catalogH.Show}))

	r.Handle("/login", router.Methods(router.MethodHandlers{Get: authH.LoginPage, Post: authH.Login}))
	r.Handle("/register", router.Methods(router.MethodHandlers{Get: authH.RegisterPage, Post: authH.Register}))
	r.Handle("/logout", router.Methods(router.MethodHandlers{Post: authH.Logout}))

	r.Handle("/cart", router.Methods(router.MethodHandlers{Get: orderH.ViewCart}))
	r.Handle("/cart/add", router.Methods(router.MethodHandlers{Post: orderH.AddToCart}))
	r.Handle("/cart/remove/{id}", router.Methods(router.MethodHandlers{Post: orderH.RemoveFromCart}))

	r.Prefix("", func(authed router.Router[core.HandlerFunc]) {
		authed.Use(RequireSSRAuth(a))
		authed.Handle("/checkout", router.Methods(router.MethodHandlers{Post: orderH.Checkout}))
		authed.Handle("/orders", router.Methods(router.MethodHandlers{Get: orderH.OrdersPage}))
	})

	r.Prefix("/admin/products", func(admin router.Router[core.HandlerFunc]) {
		admin.Use(
			RequireSSRAuth(a),
			authbourbon.RequireRole("admin"),
			authbourbon.RequirePermission(a.Authorizer, "admin:view"),
		)
		admin.Handle("/", router.Methods(router.MethodHandlers{Get: adminH.Index, Post: adminH.CreateProduct}))
		admin.Handle("/new", router.Methods(router.MethodHandlers{Get: adminH.NewProductPage}))
		admin.Handle("/{id}/edit", router.Methods(router.MethodHandlers{Get: adminH.EditProductPage}))
		admin.Handle("/{id}/update", router.Methods(router.MethodHandlers{Post: adminH.UpdateProduct}))
		admin.Handle("/{id}/delete", router.Methods(router.MethodHandlers{Post: adminH.DeleteProduct}))
	})
}
