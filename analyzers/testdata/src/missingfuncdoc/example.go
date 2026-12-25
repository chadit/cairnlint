package missingfuncdoc

// Reported: a declaration with no comment, whatever its name or size.

func undocumentedFunc(retries int) int { // want `func undocumentedFunc has no doc comment; add one that says what the name does not`
	total := 0
	for attempt := range retries {
		total += attempt
	}

	return total
}

func UndocumentedExported(name string) string { // want `func UndocumentedExported has no doc comment`
	return "hi " + name
}

type undocumentedType struct{ hits int }

func (u *undocumentedType) undocumentedMethod() { // want `method undocumentedMethod has no doc comment`
	u.hits++
}

func ( // want `method splitReceiver has no doc comment`
	u *undocumentedType,
) splitReceiver() {
	u.hits--
}

func oneLineHelper(n int) int { return n * 2 } // want `func oneLineHelper has no doc comment`

func bodyless(n int) int // want `func bodyless has no doc comment`

func init() { // want `func init has no doc comment`
	undocumentedVar++
}

func TestConnection() bool { // want `func TestConnection has no doc comment`
	return undocumentedVar > 0
}

// Reported: a comment that gives the function no doc text.

//go:noinline
func directiveOnly() {} // want `func directiveOnly has no doc comment`

//nolint:gochecknoinits // registers the default at load
func init() { // want `func init has no doc comment`
	undocumentedVar--
}

/* */
func emptyComment() {} // want `func emptyComment has no doc comment`

// detachedComment lost its comment to the blank line below.

func detachedComment() {} // want `func detachedComment has no doc comment`

// lineComment has the doc text the analyzer asks for.
func lineComment() {}

/* blockComment is documented in the other comment form. */
func blockComment() {}

// directiveWithText stays out of line so a profile shows it by name.
//
//go:noinline
func directiveWithText() {}

type undocumentedInterface interface {
	undocumentedInterfaceMethod() error
}

const undocumentedConst = 3

var undocumentedVar = undocumentedConst

var funcLiteral = func(n int) int {
	return n + undocumentedConst
}

//nolint: gochecknoinits
func init() { // want `func init has no doc comment`
	undocumentedVar = undocumentedConst
}
