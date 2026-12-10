package testread

// Quiet: the wasm host calls testExport by its export name, as syscall/js's
// TestWasmExport does from JavaScript.
//
//go:wasmexport testExport
func testExport(a int32, b int64) int64 {
	return int64(a) + b
}

// Quiet: a blank line between the directive and the func still leaves the
// directive on it, since the compiler keeps pragmas until the next declaration
// ends.
//
//go:wasmexport spacedExport

func spacedExport() int32 {
	return 1
}

// Flagged: the directive ends with the const declaration it sits on, so it
// leaves strayHelper unexported.
//
//go:wasmexport strayExport
const strayLimit = 1

func strayHelper() int32 { // want `^func strayHelper in a _test\.go file is never read by the package's tests; delete it$`
	return strayLimit
}
