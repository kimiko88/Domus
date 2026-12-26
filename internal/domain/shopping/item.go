package shopping

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

var (
	ErrItemNotFound = errors.New("shopping: item not found")
	ErrInvalidItem = errors.New("shopping: item name is required and must be at most 200 characters")
	ErrDuplicateItem = errors.New("shopping: an active item with this identity already exists")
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

// ItemIdentity returns the canonical identity used to deduplicate active shopping items.
func ItemIdentity(item *Item) string {
	name := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(item.Name)), " "))
	store := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(item.Supermarket)), " "))
	return name + "|" + string(item.Category) + "|" + store
}

// MergeQuantities sums numeric quantities when their units match. When they
// cannot be safely converted, it preserves both values in the same record.
func MergeQuantities(existing, incoming string) (string, bool) {
	existing = strings.TrimSpace(existing)
	incoming = strings.TrimSpace(incoming)
	if incoming == "" { return existing, false }
	if existing == "" { return incoming, true }
	parse := func(value string) (float64, string, bool) {
		fields := strings.Fields(value)
		if len(fields) == 0 { return 0, "", false }
		number, err := strconv.ParseFloat(fields[0], 64)
		if err != nil { return 0, "", false }
		return number, strings.ToLower(strings.Join(fields[1:], " ")), true
	}
	left, leftUnit, leftOK := parse(existing)
	right, rightUnit, rightOK := parse(incoming)
	if !leftOK || !rightOK || leftUnit != rightUnit {
		combined := existing + " + " + incoming
		return combined, combined != existing
	}
	total := left + right
	if total < 0 || total > 1000000 { return existing, false }
	value := strconv.FormatFloat(total, 'f', -1, 64)
	if leftUnit != "" { value += " " + leftUnit }
	return value, value != existing
}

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
