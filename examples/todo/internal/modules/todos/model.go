package todos

import "time"

// Todo represents a task stored in SQLite and rendered in SSR pages.
type Todo struct {
	ID          string    `db:"id,primary" json:"id"`
	Title       string    `db:"title" json:"title"`
	Description string    `db:"description" json:"description"`
	Priority    string    `db:"priority" json:"priority"`
	Completed   bool      `db:"completed" json:"completed"`
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
	UpdatedAt   time.Time `db:"updated_at" json:"updated_at"`
}

// TableName declares the backing SQL table.
func (Todo) TableName() string { return "todos" }
