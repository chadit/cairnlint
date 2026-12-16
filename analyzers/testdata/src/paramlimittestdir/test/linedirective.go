//line :100
package test

// Not reported: the //line directive above gives this file an empty
// filename, but its real path still sits in a test/ directory.
func seedObjectKey(server, config, bucket string, payload []byte) string {
	return server + "/" + config + "/" + bucket + "/" + string(payload)
}
