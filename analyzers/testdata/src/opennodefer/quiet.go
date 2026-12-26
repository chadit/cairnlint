package opennodefer

import (
	"io"
	"os"
)

// holder is another owner a file can be handed to.
type holder struct {
	file  *os.File
	close func() error
}

// consume borrows a reader, so its caller still owns the Close.
func consume(reader io.Reader) { io.Copy(io.Discard, reader) }

// consumeAll borrows every reader in the slice.
func consumeAll(readers []io.Reader) { io.Copy(io.Discard, io.MultiReader(readers...)) }

// consumeHolder borrows the file in owner.
func consumeHolder(owner *holder) { consume(owner.file) }

// fill reports the error of a read.
func fill(reader io.Reader) error {
	_, err := io.Copy(io.Discard, reader)

	return err
}

// inspect uses the file even when err is nil, so treating the call as
// just an error check would make Close look like the first use.
func inspect(file *os.File, err error) { println(file, err) }

// run stands in for a callee that may skip its function literal, which a caller cannot rule out.
func run(work func()) { work() }

// release takes the Close as a method value, so the function that opened the file never calls it.
func release(closeFile func() error) error { return closeFile() }

// closeQuietly is a helper that a defer hands the file to.
func closeQuietly(closer io.Closer) { _ = closer.Close() }

// Not flagged: the Close is deferred.
func deferredClose(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	consume(f)

	return nil
}

// Not flagged: the early Close before the remove stays beside a defer.
func earlyCloseBesideDefer(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	consume(f)
	f.Close()

	return os.Remove(path)
}

// Not flagged: a deferred closure closes the file.
func deferredClosure(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	consume(f)
	f.Close()

	return nil
}

// Not flagged: a defer passes the file to a helper.
func deferredHelper(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer closeQuietly(f)

	consume(f)
	f.Close()

	return nil
}

// Not flagged: a closure above the open defers the Close of whatever file the variable holds.
func deferredClosureBefore(path string) error {
	var (
		f   *os.File
		err error
	)

	defer func() {
		if f != nil {
			f.Close()
		}
	}()

	f, err = os.Open(path)
	if err != nil {
		return err
	}

	consume(f)
	f.Close()

	return nil
}

// Not flagged: a closure above the open is stored in a variable, so it may own the Close.
func assignedClosureBefore(path string) error {
	var (
		f   *os.File
		err error
	)

	release := func() { f.Close() }

	f, err = os.Open(path)
	if err != nil {
		return err
	}

	consume(f)
	f.Close()
	release()

	return nil
}

// Not flagged: opening the file is the whole operation.
func openIsWholeOperation(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	f.Close()

	return nil
}

// Not flagged: opening is the whole operation, and the Close error is returned.
func openIsWholeOperationReturned(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	return f.Close()
}

// Not flagged: a comparison with a sentinel checks the error too.
func openIsWholeOperationWithSentinel(path string) error {
	f, err := os.Open(path)
	if err == os.ErrNotExist {
		return err
	}

	f.Close()

	return nil
}

// Not flagged: opening is the whole operation in the if form too.
func openInIfInitIsWholeOperation(path string) bool {
	if f, err := os.Open(path); err == nil {
		f.Close()

		return true
	}

	return false
}

// Not flagged: the caller gets the file on one path.
func returned(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	if info, statErr := f.Stat(); statErr == nil && info.Size() > 0 {
		return f, nil
	}

	f.Close()

	return nil, io.ErrUnexpectedEOF
}

// Not flagged: a field may own the Close.
func assignedToField(path string, owner *holder) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	owner.file = f
	f.Close()
}

// Not flagged: the open sets a field, so there is no variable to follow.
func openedIntoField(path string, owner *holder) {
	var err error

	owner.file, err = os.Open(path)
	if err != nil {
		return
	}

	consume(owner.file)
	owner.file.Close()
}

// Not flagged: another variable may own the Close.
func assignedToVariable(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	kept := (f)
	f.Close()
	consume(kept)
}

// Not flagged: a var declaration is another variable too.
func assignedToDeclaredVariable(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	var reader io.Reader = f

	consume(reader)
	f.Close()
}

// Not flagged: a conversion still holds the file.
func assignedThroughConversion(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	reader := io.Reader(f)
	consume(reader)
	f.Close()
}

// Not flagged: the pointer reaches the variable.
func addressTaken(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	kept := &f
	consume(*kept)
	f.Close()
}

// Not flagged: a channel receiver may own the Close.
func sentOnChannel(path string, files chan<- *os.File) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	files <- f
	f.Close()
}

// Not flagged: a composite literal that is assigned may own the Close.
func literalAssigned(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	owner := &holder{file: f}
	consumeHolder(owner)
	f.Close()
}

// Not flagged: a composite literal that is ranged over is not a call argument.
func literalRangedOver(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	for _, reader := range []io.Reader{f} {
		consume(reader)
	}

	f.Close()
}

// Not flagged: append stores the file in a slice.
func appended(path string, files []*os.File) []*os.File {
	f, err := os.Open(path)
	if err != nil {
		return files
	}

	files = append(files, f)
	f.Close()

	return files
}

// Not flagged: the method value may be what closes the file.
func methodValueHandedOver(path string, owner *holder) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	owner.close = f.Close
	f.Close()
}

// Not flagged: the caller may run the closure that closes the file.
func closureHandedOver(path string, wait bool) func() {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}

	if wait {
		return func() { f.Close() }
	}

	f.Close()

	return nil
}

// Not flagged: every plain Close sits in a nested block.
func closeInNestedBlock(path string, head []byte) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	if _, err := f.Read(head); err != nil {
		f.Close()

		return nil, err
	}

	return os.Create(string(head))
}

// Not flagged: a separate success block after the open is a nested block. Review keeps this one.
func closeInSeparateSuccessBlock(path string) {
	f, err := os.Open(path)
	if err == nil {
		consume(f)
		f.Close()
	}
}

// Not flagged: a bare block is a nested block too.
func closeInBareBlock(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	consume(f)

	{
		f.Close()
	}
}

// Not flagged: the Close in an else branch may not run.
func closeInElseBranch(path string, skip bool) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	if skip {
		consume(f)
	} else if err := f.Close(); err != nil {
		println(err.Error())
	}
}

// Not flagged: the right side of && may not run.
func closeRightOfAnd(path string, done bool) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}

	consume(f)

	return done && f.Close() == nil
}

// Not flagged: the right side of || may not run.
func closeRightOfOr(path string, done bool) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}

	consume(f)

	return done || f.Close() == nil
}

// Not flagged: the plain Close sits in a function literal that may not run.
func closeInFuncLiteral(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	consume(f)
	run(func() { f.Close() })
}

// Not flagged: the callee closes the file through the method value.
func methodValueAsArgument(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	consume(f)

	return release(f.Close)
}

// Not flagged: the return leaves the list, so only the goto reaches the Close.
func closeAfterReturn(path string, head []byte) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	if _, err = f.Read(head); err != nil {
		goto failed
	}

	return nil

failed:
	f.Close()

	return err
}

// Not flagged: the goto leaves the list, so the Close it jumps over may not run.
func closeAfterGoto(path string, head []byte) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	if _, err = f.Read(head); err != nil {
		goto failed
	}

	goto done

failed:
	f.Close()

done:
	return err
}

// Not flagged: the post statement of a loop is not in the list of the open.
func openInLoopInit(path string) {
	for f, err := os.Open(path); err == nil; err = f.Close() {
		consume(f)
	}
}

// Not flagged: a value that replaces the file before the Close ends the scan.
func replacedBeforeClose(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	consume(f)

	f = os.Stdin
	f.Close()
}

// Not flagged: Open on an os.Root is another function.
func openedInRoot(root *os.Root, path string) {
	f, err := root.Open(path)
	if err != nil {
		return
	}

	consume(f)
	f.Close()
}

// Not flagged: a Close on a file open for writing can report a delayed write error.
func openedForWriting(path string) error {
	created, err := os.Create(path)
	if err != nil {
		return err
	}

	created.WriteString("created")
	created.Close()

	temp, err := os.CreateTemp("", path)
	if err != nil {
		return err
	}

	temp.WriteString("temp")
	temp.Close()

	appending, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	appending.WriteString("appended")

	return appending.Close()
}

// Not flagged: a file that is never closed is left to review.
func neverClosed(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	consume(f)

	return nil
}

// Not flagged: there is no file variable to follow.
func blankFile(path string) error {
	_, err := os.Open(path)

	return err
}

// Not flagged: a bare return hands the file back through the named result.
func returnedByName(path string) (f *os.File, err error) {
	f, err = os.Open(path)
	if err != nil {
		return
	}

	if info, statErr := f.Stat(); statErr == nil && info.Size() > 0 {
		return
	}

	f.Close()

	return nil, io.ErrUnexpectedEOF
}

// Not flagged: a loop that ends before its first pass never runs the post statement.
func closeInLoopPost(path string, tries int) {
	f, err := os.Open(path)
	if err != nil {
		return
	}

	consume(f)

	for ; tries > 0; f.Close() {
		tries = 0
	}
}

// A nil file also signals that the open failed.
func checkNilFile(path string) error {
	f, err := os.Open(path)
	if f == nil {
		return err
	}

	return f.Close()
}

// The assignment takes effect after the immediate Close.
func clearAfterProbe(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	f, err = nil, f.Close()

	return err
}

// The outer call runs after the immediate Close.
func wrapClose(path string, wrap func(error) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	return wrap(f.Close())
}

// The conversion does no work before the Close.
func conversionBeforeClose(path string, join func(error, error) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	return join(error(nil), f.Close())
}

// The callback cannot run until after the Close.
func callbackBeforeClose(path string, after func(func(), error) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	return after(func() { println(path) }, f.Close())
}

// Both comparisons check whether the same open failed.
func checkErrorAndFile(path string) error {
	f, err := os.Open(path)
	if err != nil || f == nil {
		return err
	}

	return f.Close()
}

// The default case still defers the Close of the original file.
func fallbackInCase(path, fallback string) error {
	f, err := os.Open(path)
	switch {
	case err != nil:
		f, err = os.Open(fallback)
		if err != nil {
			return err
		}
		defer f.Close()
	default:
		defer f.Close()
	}

	consume(f)

	return f.Close()
}

// The defer after the else if still sees the first file when the open succeeded.
func fallbackInElseIf(path, fallback string) error {
	f, err := os.Open(path)
	if err == nil || fallback != "" {
		if err == nil {
			consume(f)
		} else if f, err = os.Open(fallback); err != nil {
			return err
		}

		defer f.Close()
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// The first iteration hands off the original file before the post statement replaces it.
func replaceInLoopPost(path string, owner *holder) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}

	for ; owner.file == nil; f, err = os.Open(path) {
		owner.file = f
	}

	if err != nil {
		return err
	}

	return f.Close()
}

// The initializer and both comparisons belong to the same failure check.
func checkBothInInit(path string) error {
	var (
		f   *os.File
		err error
	)

	if f, err = os.Open(path); nil == f || err != nil {
		return err
	}

	return f.Close()
}

// The conversion passes the same file to the deferred helper.
func deferredConvertedFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer closeQuietly(io.Closer(f))

	consume(f)

	return f.Close()
}

// returnFileFromGuard leaves the Close to the caller when keep is true.
func returnFileFromGuard(path string, keep bool) (*os.File, error) {
	var (
		f   *os.File
		err error
	)

	if f, err = os.Open(path); err != nil || keep {
		return f, err
	}

	return nil, f.Close()
}

// deferCloseInElse protects every successful open even if consume panics.
func deferCloseInElse(path string) error {
	var (
		f   *os.File
		err error
	)

	if f, err = os.Open(path); err != nil {
		return err
	} else {
		defer f.Close()
	}

	consume(f)

	return f.Close()
}

// returnFileFromElseIf would give the caller a closed file if the guard deferred Close.
func returnFileFromElseIf(path string, keep bool) (*os.File, error) {
	var (
		f   *os.File
		err error
	)

	if f, err = os.Open(path); err != nil {
		return nil, err
	} else if keep {
		return f, nil
	}

	return nil, f.Close()
}
