#include "textflag.h"

// The TEXT line gives spareFrame a body and declares it, so it reads
// nothing, and nothing calls spareFrame.
TEXT ·spareFrame(SB), NOSPLIT, $0-0
	RET
