package longreceivername

// LineItem holds a charge in cents.
type LineItem int

// Credit is flagged on a value receiver.
func (item LineItem) Credit() bool { // want `receiver name "item" is longer than two characters; use one or two initials of LineItem`
	return item < 0
}

// Invoice is a struct with a pointer receiver.
type Invoice struct{ total int }

// Add is flagged at three characters, the first length over the limit.
func (inv *Invoice) Add(cents int) { // want `receiver name "inv" is longer than two characters; use one or two initials of Invoice`
	inv.total += cents
}

// Box uses one type argument to test how receiverInfo finds the type name in an ast.IndexExpr.
type Box[T any] struct{ content T }

// Content is flagged on a generic receiver.
func (box *Box[T]) Content() T { // want `receiver name "box" is longer than two characters; use one or two initials of Box`
	return box.content
}

// Pair uses two type arguments to test how receiverInfo finds the type name in an ast.IndexListExpr.
type Pair[K comparable, V any] struct {
	key   K
	value V
}

// Key is flagged on a receiver with two type arguments.
func (pair Pair[K, V]) Key() K { // want `receiver name "pair" is longer than two characters; use one or two initials of Pair`
	return pair.key
}

// orderContext carries the order a request works on.
type orderContext struct{ orderID string }

// ID is flagged although ctx is a common abbreviation.
func (ctx orderContext) ID() string { // want `receiver name "ctx" is longer than two characters; use one or two initials of orderContext`
	return ctx.orderID
}

// parseError reports the line that did not parse.
type parseError struct{ reason string }

// Error is flagged although err is a common abbreviation.
func (err parseError) Error() string { // want `receiver name "err" is longer than two characters; use one or two initials of parseError`
	return err.reason
}

// Étage is a floor number.
type Étage int

// Above is flagged at three characters outside ASCII.
func (éta Étage) Above() bool { // want `receiver name "éta" is longer than two characters; use one or two initials of Étage`
	return éta > 0
}
