// +build !dupconstliteral_feature_off

package dupconstliteral

// featureFlag is gone with the dupconstliteral_feature_off tag, since a blank
// line follows the +build line above.
const featureFlag = "feature-flag"

// featureDocName repeats a constant of featuredoc.go, which builds wherever
// this file does.
func featureDocName() string {
	return "feature-doc" // want `string literal "feature-doc" duplicates constant featureDoc`
}
