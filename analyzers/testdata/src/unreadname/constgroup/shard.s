// shardShift returns shardBits, which go_asm.h defines as const_shardBits.
// shardMask's const_shardMask appears only in this comment, so it reads
// nothing. The fixtures are type-checked only, so this file is never
// assembled.

#include "go_asm.h"
#include "textflag.h"
#include "shard.h"
#include "shard.hpp"

TEXT ·shardShift(SB), NOSPLIT, $0-8
	MOVQ	$const_shardBits, ret+0(FP)
	RET

// shardSeed returns café, a constant whose name is not ASCII.
TEXT ·shardSeed(SB), NOSPLIT, $0-8
	MOVQ	$const_café, ret+0(FP)
	RET

// shardStep returns shardStride, which shard.h defines as STRIDE.
TEXT ·shardStep(SB), NOSPLIT, $0-8
	MOVQ	$STRIDE, ret+0(FP)
	RET

// shardLevels returns shardDepth, which include/shard_depth.h defines as
// DEPTH.
TEXT ·shardLevels(SB), NOSPLIT, $0-8
	MOVQ	$DEPTH, ret+0(FP)
	RET

// shardSpan returns shardWidth, which shard.hpp defines as WIDTH.
TEXT ·shardSpan(SB), NOSPLIT, $0-8
	MOVQ	$WIDTH, ret+0(FP)
	RET
