// shardShift returns shardBits, which go_asm.h defines as const_shardBits.
// shardMask's const_shardMask appears only in this comment, so it reads
// nothing. The fixtures are type-checked only, so this file is never
// assembled.

#include "go_asm.h"
#include "textflag.h"

TEXT ·shardShift(SB), NOSPLIT, $0-8
	MOVQ	$const_shardBits, ret+0(FP)
	RET

// shardSeed returns café, a constant whose name is not ASCII.
TEXT ·shardSeed(SB), NOSPLIT, $0-8
	MOVQ	$const_café, ret+0(FP)
	RET
