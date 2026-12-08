// Only a plan9 build assembles this file, so plan9Stride has a reader in
// no linux or darwin build. DATA assembles on every GOARCH, unlike an
// instruction such as MOVQ.

#include "go_asm.h"
#include "textflag.h"

DATA plan9Stride<>+0(SB)/8, $const_plan9Stride
GLOBL plan9Stride<>(SB), (NOPTR+RODATA), $8
