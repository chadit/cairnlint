package linedir_test

// fakeParser is the Parser double the scan must find.
type fakeParser struct{ calls int }

// Parse counts the call.
func (f *fakeParser) Parse(string) (int, error) {
	f.calls++

	return f.calls, nil
}
