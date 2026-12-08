// Each DATA directive reads one constant, and DATA assembles on every
// GOARCH, so the export-data build of this package passes on arm64 too.
// shardMask's const_shardMask appears only in this comment, so it reads
// nothing.

#include "go_asm.h"
#include "textflag.h"
#include "shard.h"
#include "shard.hpp"

DATA shardBits<>+0(SB)/8, $const_shardBits
GLOBL shardBits<>(SB), (NOPTR+RODATA), $8

// café is a constant whose name is not ASCII.
DATA shardSeed<>+0(SB)/8, $const_café
GLOBL shardSeed<>(SB), (NOPTR+RODATA), $8

// shard.h defines STRIDE as shardStride.
DATA shardStride<>+0(SB)/8, $STRIDE
GLOBL shardStride<>(SB), (NOPTR+RODATA), $8

// include/shard_depth.h defines DEPTH as shardDepth.
DATA shardDepth<>+0(SB)/8, $DEPTH
GLOBL shardDepth<>(SB), (NOPTR+RODATA), $8

// shard.hpp defines WIDTH as shardWidth.
DATA shardWidth<>+0(SB)/8, $WIDTH
GLOBL shardWidth<>(SB), (NOPTR+RODATA), $8
