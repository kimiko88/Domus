package shopping

import (
	"errors"
	"time"
)

var (
	ErrItemNotFound = errors.New("shopping: item not found")
	ErrInvalidItem = errors.New("shopping: item name is required and must be at most 200 characters")
)

type Category string

const (
	CategoryGrocery  Category = "alimentari"
	CategoryProduce  Category = "frutta_verdura"
	CategoryBeverage Category = "bevande"
	CategoryPersonal Category = "igiene"
	CategoryHome     Category = "casa"
	CategoryOther    Category = "altro"
)

type Item struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Quantity    string     `json:"quantity,omitempty"`
	Category    Category   `json:"category"`
	Supermarket string     `json:"supermarket,omitempty"`
	Completed   bool       `json:"completed"`
	AddedBy     string     `json:"added_by"`
	CompletedBy *string    `json:"completed_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}
