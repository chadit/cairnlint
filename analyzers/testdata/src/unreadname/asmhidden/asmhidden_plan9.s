// step returns stride through the STRIDE macro, which stride.h defines. A
// plan9 file keeps the linux and darwin builds of the fixtures from opening
// the missing header. The fixtures are type-checked only, so this file is
// never assembled.

#include "go_asm.h"
#include "textflag.h"
#include "stride.h"

TEXT ·step(SB), NOSPLIT, $0-8
	MOVQ	$STRIDE, ret+0(FP)
	RET
