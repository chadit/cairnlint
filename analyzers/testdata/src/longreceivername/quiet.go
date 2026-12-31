package longreceivername

// Refund is not flagged with two initials.
func (li LineItem) Refund() LineItem {
	return -li
}

// Total is not flagged with one initial.
func (i *Invoice) Total() int {
	return i.total
}

// Below is not flagged because two characters outside ASCII are within the
// limit, whatever their length in bytes.
func (éé Étage) Below() bool {
	return éé < 0
}

// Kind is not flagged because the receiver has no name.
func (LineItem) Kind() string {
	return "line item"
}

// Unit is not flagged because the receiver is blank.
func (_ LineItem) Unit() string {
	return "cents"
}

// Doubled is not flagged here because selfreceiver reports this.
func (this LineItem) Doubled() LineItem {
	return this + this
}

// Halved is not flagged here because selfreceiver reports self.
func (self LineItem) Halved() LineItem {
	return self / 2
}

// Tripled is not flagged because the length is checked and not the match with
// the type name.
func (zz LineItem) Tripled() LineItem {
	return zz * 3
}

// describe is not flagged because only a receiver is checked, not a parameter.
func describe(item LineItem) string {
	return item.Kind()
}

// source is not flagged because its method is text inside a string.
const source = `package billing

func (item LineItem) Credit() bool {
	return item < 0
}
`
