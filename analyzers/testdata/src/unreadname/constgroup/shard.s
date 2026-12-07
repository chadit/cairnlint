// shardShift returns shardBits, which go_asm.h defines as const_shardBits.
// The fixtures are type-checked only, so this file is never assembled.

#include "go_asm.h"
#include "textflag.h"

TEXT ·shardShift(SB), NOSPLIT, $0-8
	MOVQ	$const_shardBits, ret+0(FP)
	RET
