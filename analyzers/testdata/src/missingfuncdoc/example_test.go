package missingfuncdoc_test

import (
	"os"
	"testing"
)

type replicateRetryEnv struct{ imageIDs []string }

func (env *replicateRetryEnv) expectMidasEncryptionKeys(t *testing.T, imageID string) { // want `method expectMidasEncryptionKeys has no doc comment`
	t.Helper()

	env.imageIDs = append(env.imageIDs, imageID)
}

func (env *replicateRetryEnv) expectDownloadToken(imageID string) { // want `method expectDownloadToken has no doc comment`
	env.imageIDs = append(env.imageIDs, imageID)
}

func (env *replicateRetryEnv) SetupTest() { // want `method SetupTest has no doc comment`
	env.imageIDs = nil
}

func (env *replicateRetryEnv) BenchmarkMethod() {} // want `method BenchmarkMethod has no doc comment`

func (env *replicateRetryEnv) TestSuiteMethod() {}

func TestMain(m *testing.M) { // want `func TestMain has no doc comment`
	os.Exit(m.Run())
}

func Testdata() string { // want `func Testdata has no doc comment`
	return "testdata"
}

func NewEnv() *replicateRetryEnv { // want `func NewEnv has no doc comment`
	return &replicateRetryEnv{}
}

func TestReplicate(t *testing.T) {
	env := NewEnv()
	env.expectMidasEncryptionKeys(t, "private/1")
	env.expectDownloadToken("private/2")
}

func BenchmarkReplicate(b *testing.B) {
	for b.Loop() {
		NewEnv()
	}
}

func FuzzReplicate(f *testing.F) {
	f.Fuzz(func(t *testing.T, imageID string) {
		NewEnv().expectDownloadToken(imageID)
	})
}

func Example() {
	NewEnv()
}

func Example_replicate() {
	NewEnv()
}
