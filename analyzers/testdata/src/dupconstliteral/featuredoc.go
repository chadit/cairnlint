// +build !dupconstliteral_feature_off
package dupconstliteral

// featureDoc is in every build: no blank line follows the +build line above,
// so the go command reads that line as package documentation.
const featureDoc = "feature-doc"

// featureFlagName keeps its literal, since this file still builds when the
// dupconstliteral_feature_off tag removes featureFlag.
func featureFlagName() string {
	return "feature-flag"
}
