// Package orders keeps the depot's open orders.
package orders

import "example.invalid/depot/stock"

// Order is one customer's request for a part.
type Order struct {
	Part     string
	Quantity int
}

// Cancel puts an order's parts back on the shelf.
func Cancel(shelf *stock.Shelf, o Order) {
	shelf.Release(o.Part, o.Quantity)
}

// Place takes an order's parts off the shelf.
func Place(shelf *stock.Shelf, o Order) bool {
	return shelf.Reserve(o.Part, o.Quantity)
}

// Close takes a shelf out of use once nothing is on order.
func Close(shelf *stock.Shelf, open []Order) bool {
	if len(open) > 0 {
		return false
	}
	shelf.Cancel()
	return true
}
