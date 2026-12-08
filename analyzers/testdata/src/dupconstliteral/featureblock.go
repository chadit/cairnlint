/* featureblock.go opens on a block comment. */
// +build !dupconstliteral_feature_off

package dupconstliteral

// featureBlockName keeps its literal: the go command reads no +build line
// after a block comment, so this file still builds when the
// dupconstliteral_feature_off tag removes featureFlag.
func featureBlockName() string {
	return "feature-flag"
}
