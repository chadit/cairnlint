//go:build !amd64

// frame_test.go declares frameBytes without a body on every GOARCH, so this
// stub gives it one where frame_amd64.s does not build and the package still
// compiles. TestFrameBytes skips on these GOARCHes.

#include "textflag.h"

TEXT ·frameBytes(SB), NOSPLIT, $0-8
	RET
