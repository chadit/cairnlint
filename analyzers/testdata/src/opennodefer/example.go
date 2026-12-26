package opennodefer

import (
	"bufio"
	"errors"
	"io"
	"os"
)

// Flagged: a Close that is a statement of its own, with the full default message.
func closeStatement(path string) ([]byte, error) {
	f, err := os.Open(path) // want `^f is opened with os\.Open and closed without defer, so a return or panic before the Close leaks it; add defer f\.Close\(\) after the error check$`
	if err != nil {
		return nil, err
	}

	data, err := io.ReadAll(f)
	f.Close()

	return data, err
}

// Flagged: the early return between the open and the Close leaks the file.
func returnBeforeClose(path string) ([]byte, error) {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return nil, err
	}

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}

	f.Close()

	return data, nil
}

// Flagged: the Close result goes to the blank identifier.
func closeAssignedToBlank(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	_, err = f.Stat()
	_ = f.Close()

	return err
}

// Flagged: the Close is a return operand.
func closeReturned(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)

	return f.Close()
}

// Flagged: the Close is an argument of another call in a return.
func closeJoinedInReturn(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	_, statErr := f.Stat()

	return errors.Join(statErr, f.Close())
}

// Flagged: the Close directly follows the check, but its own statement reads the file first.
func readInCloseStatement(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	return errors.Join(fill(f), f.Close())
}

// Flagged: the Close is in the init of an if.
func closeInIfInit(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)

	if err := f.Close(); err != nil {
		return err
	}

	return nil
}

// Flagged: the Close is an argument of another call in the init of an if.
func closeJoinedInIfInit(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	_, statErr := f.Stat()
	if err = errors.Join(statErr, f.Close()); err != nil {
		return err
	}

	return nil
}

// Flagged: the Close is in the init of a switch.
func closeInSwitchInit(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)

	switch err := f.Close(); {
	case errors.Is(err, os.ErrClosed):
		return nil
	default:
		return err
	}
}

// Flagged: the condition of an if always runs too.
func closeInIfCondition(path string) bool {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return false
	}

	consume(f)

	if f.Close() != nil {
		return false
	}

	return true
}

// Flagged: the left side of || always runs.
func closeLeftOfOr(path string, strict bool) bool {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return false
	}

	consume(f)

	return f.Close() != nil || strict
}

// Flagged: a comparison evaluates both sides.
func closeRightOfComparison(path string, want error) bool {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return false
	}

	consume(f)

	return want == f.Close()
}

// Flagged: a file passed to a function still belongs to the caller.
func passedToFunction(path string) {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return
	}

	consume(f)
	f.Close()
}

// Flagged: the reader borrows the file, and the caller closes it.
func wrappedInReader(path string) (string, error) {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return "", err
	}

	line, err := bufio.NewReader(f).ReadString('\n')
	f.Close()

	return line, err
}

// Flagged: a composite literal that is a call argument lends the file to the callee.
func literalAsArgument(path string) {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return
	}

	consumeAll([]io.Reader{f})
	consumeHolder(&holder{file: f})
	f.Close()
}

// Flagged: blank is not another variable.
func assignedToBlank(path string) {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return
	}

	_ = f
	f.Close()
}

// Flagged: the file is open for the whole if body, and the Close always runs there.
func openInIfInit(path string, head []byte) {
	if f, err := os.Open(path); err == nil { // want `f is opened with os\.Open`
		io.ReadFull(f, head)
		f.Close()
	}
}

// Flagged: the init of an error check opens the file, and the Close follows the if.
func openInErrorCheckInit(path string) error {
	var (
		f   *os.File
		err error
	)

	if f, err = os.Open(path); err != nil { // want `f is opened with os\.Open`
		return err
	}

	consume(f)

	return f.Close()
}

// Flagged: a nil file guards the failure path, so the Close is looked for after the if.
func nilFileInErrorCheckInit(path string) error {
	var (
		f   *os.File
		err error
	)

	if f, err = os.Open(path); f == nil { // want `f is opened with os\.Open`
		return err
	}

	consume(f)

	return f.Close()
}

// Flagged: a label in front of the open doesn't move it to another list.
func openUnderLabel(path string, tries int) {
retry:
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		if tries--; tries > 0 {
			goto retry
		}

		return
	}

	consume(f)
	f.Close()
}

// Flagged: the Close sits under a label in the same list.
func closeUnderLabel(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	info, err := f.Stat()
	if err != nil {
		goto done
	}

	println(info.Name())

done:
	f.Close()

	return err
}

// Flagged: the file is closed early so that it can be removed.
func closedBeforeRemove(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)
	f.Close()

	return os.Remove(path)
}

// Flagged: only the first open, since the defer releases the second file.
func reopenedWithDefer(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)
	f.Close()

	f, err = os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	consume(f)

	return nil
}

// Flagged: only the first open, since the closure below the second one releases that file.
func reopenedWithDeferredClosure(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)
	f.Close()

	f, err = os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	consume(f)

	return nil
}

// Flagged: only the second open, since the first defer already holds its own file.
func reopenedAfterDefer(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	f, err = os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)
	f.Close()

	return nil
}

// Flagged: only the first open. The fallback may not run, so the one Close further down releases either file.
func conditionalFallback(path, fallback string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		f, err = os.Open(fallback)
	}

	if err != nil {
		return err
	}

	consume(f)
	f.Close()

	return nil
}

// Flagged: only the outer file. The defer releases an inner variable of the same name.
func shadowedByDeferred(path, other string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	if other != "" {
		f, err := os.Open(other)
		if err != nil {
			return err
		}
		defer f.Close()

		consume(f)
	}

	f.Close()

	return nil
}

// Flagged: a defer per iteration would hold every file, so the message asks for a function.
func openInLoop(paths []string) {
	for _, path := range paths {
		f, err := os.Open(path) // want `^f is opened with os\.Open and closed without defer, so a return or panic before the Close leaks it; move the loop body into a function that defers f\.Close\(\)$`
		if err != nil {
			continue
		}

		consume(f)
		f.Close()
	}
}

// Flagged: the error is discarded, but the file is used before the Close.
func blankError(path string) {
	f, _ := os.Open(path) // want `f is opened with os\.Open`
	consume(f)
	f.Close()
}

// Flagged: a discarded error has no check, so the call in between is other work.
func blankErrorThenOtherWork(path string) {
	var f *os.File

	f, _ = os.Open(path) // want `f is opened with os\.Open`
	run(func() { count := 1; println(count) })
	f.Close()
}

// Flagged: an if with an init checks the error of other work.
func otherWorkInIfInit(path, dir string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	if err = os.Chdir(dir); err != nil {
		return err
	}

	f.Close()

	return nil
}

// Flagged: the else branch does work while the file is open.
func otherWorkInElse(path, dir string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	} else {
		os.Mkdir(dir, 0o750)
	}

	f.Close()

	return nil
}

// Flagged: an if on the success path does work while the file is open.
func otherWorkOnSuccess(path, dir string) {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err == nil {
		os.Mkdir(dir, 0o750)
	}

	f.Close()
}

// Flagged: an if on something other than the error is work, though its body reads the error.
func otherCondition(path, dir string) {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return
	}

	if dir != "" {
		println(dir, err)
	}

	f.Close()
}

// Flagged: an assignment that reuses the error is other work.
func otherWorkAssignsError(path, dir string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	err = os.Chdir(dir)
	f.Close()

	return err
}

// Flagged: a call that takes the error and the file does more than check the error.
func callTakesErrorAndFile(path string) {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	inspect(f, err)
	f.Close()
}

// Flagged: the defer runs the open and the Close together, so the Close is still a plain one.
func openInDeferredClosure(path string) {
	defer func() {
		f, err := os.Open(path) // want `f is opened with os\.Open`
		if err != nil {
			return
		}

		consume(f)
		f.Close()
	}()
}

// Flagged: an assigned closure that opens the file itself is not another owner.
func openInAssignedClosure(path string) func() {
	work := func() {
		f, err := os.Open(path) // want `f is opened with os\.Open`
		if err != nil {
			return
		}

		consume(f)
		f.Close()
	}

	return work
}

// Flagged: the deferred call takes the file's name, not the file.
func deferTakesName(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())

	consume(f)
	f.Close()

	return nil
}

// Flagged: a closure above the open only reads the variable.
func readInClosureBefore(path string) error {
	var (
		f   *os.File
		err error
	)

	defer func() {
		if f != nil {
			println(f.Name())
		}
	}()

	f, err = os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)
	f.Close()

	return nil
}

// Flagged: the error goes to a slice element, but the file is still a variable.
func errorIntoElement(path string, errs []error) {
	var f *os.File

	f, errs[0] = os.Open(path) // want `f is opened with os\.Open`
	consume(f)
	f.Close()
}

// A successful open leaks when skip takes the early return.
func skipAfterOpen(path string, skip bool) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil || skip {
		return err
	}

	return f.Close()
}

// The retry owns the deferred Close even though both opens use f.
func reopenedInBranch(path string, retry bool) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)
	f.Close()

	if retry {
		f, err = os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()

		consume(f)
	}

	return nil
}

// Go evaluates the argument before it defers report.
func deferredReport(path string, report func(error)) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)
	defer report(f.Close())

	return nil
}

// The right side still sees the file that the assignment clears.
func closeAndClear(path string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	consume(f)
	f, err = nil, f.Close()

	return err
}

// Chdir runs while the file is open even though it never reads f.
func workBeforeCloseArgument(path, dir string) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	return errors.Join(os.Chdir(dir), f.Close())
}

// The body still runs on success with nil on the left.
func nilBeforeError(path string) {
	if f, err := os.Open(path); nil == err { // want `f is opened with os\.Open`
		consume(f)
		f.Close()
	}
}

// The initializer can open the file even when skip bypasses the Close.
func skipAfterOpenInInit(path string, skip bool) error {
	var (
		f   *os.File
		err error
	)

	if f, err = os.Open(path); err != nil || skip { // want `f is opened with os\.Open`
		return err
	}

	return f.Close()
}

// Only report runs later. Both arguments to Join run while evaluating the defer.
func readAndCloseBeforeReport(path string, report func(error)) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil {
		return err
	}

	defer report(errors.Join(fill(f), f.Close()))

	return nil
}

// An independent return still bypasses the Close after either failure check.
func skipAfterBothChecks(path string, skip bool) error {
	f, err := os.Open(path) // want `f is opened with os\.Open`
	if err != nil || (f == nil || skip) {
		return err
	}

	return f.Close()
}

// consumeInElse still owns the file because consume only borrows it.
func consumeInElse(path string) error {
	var (
		f   *os.File
		err error
	)

	if f, err = os.Open(path); err != nil { // want `f is opened with os\.Open`
		return err
	} else {
		consume(f)
	}

	return f.Close()
}
