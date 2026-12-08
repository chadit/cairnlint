#include "go_asm.h"
#include "textflag.h"

// go_asm.h defines const_testBuild only in the test build, the only build
// that declares the names below. The TEXT line stays outside the guard
// because the symbol-list pass runs against an empty go_asm.h.
TEXT ·frameBytes(SB), NOSPLIT, $0-8
#ifdef const_testBuild
	MOVQ	$frame__size, AX
	ADDQ	$regs_sp, AX
	ADDQ	·sample(SB), AX
	ADDQ	unreadname∕asmread·limit(SB), AX
	MOVQ	os·Args(SB), BX
	MOVQ	AX, ret+0(FP)
#endif
	RET
