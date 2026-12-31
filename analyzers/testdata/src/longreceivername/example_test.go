package longreceivername_test

import (
	"testing"

	"longreceivername"
)

// UserSuite holds the state its test methods share.
type UserSuite struct{ item longreceivername.LineItem }

// reset is flagged because test files are not exempt.
func (suite *UserSuite) reset() { // want `receiver name "suite" is longer than two characters; use one or two initials of UserSuite`
	suite.item = 0
}

// credited is not flagged with two initials.
func (us *UserSuite) credited() bool {
	return us.item.Credit()
}

func TestReset(t *testing.T) {
	t.Parallel()

	suite := &UserSuite{item: -1}
	suite.reset()

	if suite.credited() {
		t.Fatal("reset left a credit")
	}
}
