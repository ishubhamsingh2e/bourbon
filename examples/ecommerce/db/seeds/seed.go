package seeds

import (
	"context"
	"time"

	"github.com/ishubhamsingh2e/bourbon/framework/auth"
	"github.com/ishubhamsingh2e/bourbon/framework/repository"
)

type seedUser struct {
	ID           string    `db:"id,primary"`
	Name         string    `db:"name"`
	Email        string    `db:"email"`
	PasswordHash string    `db:"password_hash"`
	Role         string    `db:"role"`
	CreatedAt    time.Time `db:"created_at"`
	UpdatedAt    time.Time `db:"updated_at"`
}

func (seedUser) TableName() string { return "users" }

type seedProduct struct {
	ID          string    `db:"id,primary"`
	Name        string    `db:"name"`
	Description string    `db:"description"`
	Category    string    `db:"category"`
	PriceCents  int       `db:"price_cents"`
	Stock       int       `db:"stock"`
	ImageURL    string    `db:"image_url"`
	CreatedAt   time.Time `db:"created_at"`
	UpdatedAt   time.Time `db:"updated_at"`
}

func (seedProduct) TableName() string { return "products" }

// SeedStore inserts default admin/customer demo users and sample products when empty.
func SeedStore(ctx context.Context, hasher auth.PasswordHasher) error {
	now := time.Now().UTC()

	userCount, err := repository.Query[seedUser]().Count(ctx)
	if err != nil {
		return err
	}
	if userCount == 0 {
		adminHash, err := hasher.Hash("admin1234")
		if err != nil {
			return err
		}
		customerHash, err := hasher.Hash("customer1234")
		if err != nil {
			return err
		}
		for _, u := range []seedUser{
			{ID: "u-admin", Name: "Store Admin", Email: "admin@shop.local", PasswordHash: adminHash, Role: "admin", CreatedAt: now, UpdatedAt: now},
			{ID: "u-customer", Name: "Demo Customer", Email: "buyer@shop.local", PasswordHash: customerHash, Role: "customer", CreatedAt: now, UpdatedAt: now},
		} {
			row := u
			if err := repository.Create(ctx, &row); err != nil {
				return err
			}
		}
	}

	prodCount, err := repository.Query[seedProduct]().Count(ctx)
	if err != nil {
		return err
	}
	if prodCount == 0 {
		for _, p := range []seedProduct{
			{ID: "p-mug", Name: "Ceramic Mug", Description: "Simple stoneware mug for coffee or tea.", Category: "home", PriceCents: 1800, Stock: 25, CreatedAt: now, UpdatedAt: now},
			{ID: "p-notebook", Name: "Grid Notebook", Description: "160-page lay-flat notebook.", Category: "stationery", PriceCents: 1250, Stock: 40, CreatedAt: now, UpdatedAt: now},
			{ID: "p-tote", Name: "Canvas Tote", Description: "Heavyweight cotton carryall bag.", Category: "accessories", PriceCents: 2400, Stock: 15, CreatedAt: now, UpdatedAt: now},
		} {
			row := p
			if err := repository.Create(ctx, &row); err != nil {
				return err
			}
		}
	}
	return nil
}
