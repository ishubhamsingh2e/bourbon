package store

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// User represents a registered storefront customer or admin.
type User struct {
	ID           string    `db:"id,primary" json:"id"`
	Name         string    `db:"name" json:"name"`
	Email        string    `db:"email" json:"email"`
	PasswordHash string    `db:"password_hash" json:"-"`
	Role         string    `db:"role" json:"role"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at" json:"updated_at"`
}

// TableName declares the backing SQL table.
func (User) TableName() string { return "users" }

// Product represents an item listed in the catalog.
type Product struct {
	ID          string    `db:"id,primary" json:"id"`
	Name        string    `db:"name" json:"name"`
	Description string    `db:"description" json:"description"`
	Category    string    `db:"category" json:"category"`
	PriceCents  int       `db:"price_cents" json:"price_cents"`
	Stock       int       `db:"stock" json:"stock"`
	ImageURL    string    `db:"image_url" json:"image_url"`
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
	UpdatedAt   time.Time `db:"updated_at" json:"updated_at"`
}

// TableName declares the backing SQL table.
func (Product) TableName() string { return "products" }

// FormattedPrice formats integer cents into USD display text.
func (p Product) FormattedPrice() string {
	return fmt.Sprintf("$%.2f", float64(p.PriceCents)/100.0)
}

// Order represents a completed purchase by an authenticated user.
type Order struct {
	ID         string      `db:"id,primary" json:"id"`
	UserID     string      `db:"user_id" json:"user_id"`
	TotalCents int         `db:"total_cents" json:"total_cents"`
	Status     string      `db:"status" json:"status"`
	CreatedAt  time.Time   `db:"created_at" json:"created_at"`
	UpdatedAt  time.Time   `db:"updated_at" json:"updated_at"`
	Items      []OrderItem `db:"-" model:"has_many,fk=order_id,ref=id" json:"items"`
}

// TableName declares the backing SQL table.
func (Order) TableName() string { return "orders" }

// FormattedTotal formats integer cents into USD display text.
func (o Order) FormattedTotal() string {
	return fmt.Sprintf("$%.2f", float64(o.TotalCents)/100.0)
}

// OrderItem captures an individual line item inside an Order.
type OrderItem struct {
	ID             string `db:"id,primary" json:"id"`
	OrderID        string `db:"order_id" json:"order_id"`
	ProductID      string `db:"product_id" json:"product_id"`
	ProductName    string `db:"product_name" json:"product_name"`
	Quantity       int    `db:"quantity" json:"quantity"`
	UnitPriceCents int    `db:"unit_price_cents" json:"unit_price_cents"`
}

// TableName declares the backing SQL table.
func (OrderItem) TableName() string { return "order_items" }

// LineTotalFormatted returns quantity * unit price formatted as USD.
func (oi OrderItem) LineTotalFormatted() string {
	return fmt.Sprintf("$%.2f", float64(oi.Quantity*oi.UnitPriceCents)/100.0)
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
