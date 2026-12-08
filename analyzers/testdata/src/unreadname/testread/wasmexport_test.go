package testread

// Quiet: the wasm host calls testExport by its export name, as syscall/js's
// TestWasmExport does from JavaScript.
//
//go:wasmexport testExport
func testExport(a int32, b int64) int64 {
	return int64(a) + b
}
