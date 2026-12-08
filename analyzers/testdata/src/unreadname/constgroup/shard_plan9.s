// stride returns plan9Stride, which only this GOOS's assembly reads. The
// fixtures are type-checked only, so this file is never assembled.

#include "go_asm.h"
#include "textflag.h"

TEXT ·stride(SB), NOSPLIT, $0-8
	MOVQ	$const_plan9Stride, ret+0(FP)
	RET
