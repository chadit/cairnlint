package dupconstliteral

import "runtime"

// currentOS and hostOS take their value from the build, so on linux they
// hold "linux" and on windows "windows". hostOS repeats the expression
// implicitly.
const (
	currentOS = runtime.GOOS
	hostOS
)

// isLinux keeps its literal: name == currentOS would compare with the host's own name and pass on any platform.
func isLinux(name string) bool {
	return name == "linux"
}
