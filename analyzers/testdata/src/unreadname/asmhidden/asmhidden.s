//go:build hiddeninclude

// step returns stride through the STRIDE macro, which stride.h defines. The
// hiddeninclude tag leaves this file out of every default build, whatever the
// GOOS, so no build opens the missing header and the pass always gets it as
// an ignored file.

#include "go_asm.h"
#include "textflag.h"
#include "stride.h"

TEXT ·step(SB), NOSPLIT, $0-8
	MOVQ	$STRIDE, ret+0(FP)
	RET
