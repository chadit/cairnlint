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

// isLinuxLocal keeps its literal: a local constant's scope starts after its
// own spec, so localOS reads the package's currentOS and holds the host's
// name. laterOS repeats the expression once the local currentOS exists, so it
// holds "fixed".
func isLinuxLocal(name string) bool {
	const (
		currentOS, localOS = "fixed", currentOS
		_, laterOS
	)

	return name == "linux"
}
