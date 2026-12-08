package constgroup

// plan9Quota reads workerQuota, which no file in a linux or darwin build
// reads.
func plan9Quota() int {
	return workerQuota
}
