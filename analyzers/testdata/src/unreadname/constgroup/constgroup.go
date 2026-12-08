// Package constgroup holds const groups that staticcheck's unused keeps
// whole once one member is used. It has no _test.go files, so the plain
// variant reports these constants.
package constgroup

// Reported: the workers key is left over once the chunk key is read.
const (
	configKeyRangeFetchChunk   = "RangeFetch.Chunk"
	configKeyRangeFetchWorkers = "RangeFetch.Workers" // want `^constant configKeyRangeFetchWorkers is never read; delete it$`
)

// ChunkKey returns the config key for the range fetch chunk size.
func ChunkKey() string {
	return configKeyRangeFetchChunk
}

// Reported: an exported sibling keeps the group alive for unused even though
// nothing in the package reads it.
const (
	MaxRetries     = 3
	defaultBackoff = 250 // want `^constant defaultBackoff is never read; delete it$`
)

// Reported: unused links the names of one spec even outside parentheses.
const pageSize, pageLimit = 50, 500 // want `^constant pageLimit is never read; delete it$`

// PageSize returns the page size.
func PageSize() int {
	return pageSize
}

// Quiet: nothing in the group is read or exported, so unused reports it.
const (
	staleHost = "old.example.test"
	stalePort = 8080
)

// Quiet: unused starts a new group after a blank line and reports
// cacheDir itself.
const (
	cacheRoot = "/var/cache"

	cacheDir = "/var/cache/app"
)

// CacheRoot returns the cache root.
func CacheRoot() string {
	return cacheRoot
}

// Quiet: a comment line between two specs splits unused's group too.
const (
	// logPrefix starts every line.
	logPrefix = "app: "
	// logSuffix ends every line.
	logSuffix = "\n"
)

// LogPrefix returns the line prefix.
func LogPrefix() string {
	return logPrefix
}

// Quiet: every member spells out iota, and deleting an unread one renumbers
// the rest.
const (
	levelDebug = iota
	levelInfo  = iota
	levelWarn  = iota
)

// WarnLevel returns the warning level.
func WarnLevel() int {
	return levelWarn
}

// DriveType mirrors encoding/xml/marshal_test.go, where HyperDrive is unread.
type DriveType int

// Quiet: iota numbers the group, and deleting hyperDrive would renumber the
// rest.
const (
	hyperDrive DriveType = iota
	improbabilityDrive
)

// Improbable returns the drive the package reads.
func Improbable() DriveType {
	return improbabilityDrive
}

// Quiet: permDefault repeats permOwner's value implicitly.
const (
	permOwner = 0o600
	permDefault
)

// OwnerMode returns the owner permission bits.
func OwnerMode() int {
	return permOwner
}

// Quiet: a blank name is never reported.
const (
	_         = "reserved"
	fieldName = "name"
)

// FieldName returns the field the package reads.
func FieldName() string {
	return fieldName
}

// Quiet: a lone const has no group, so unused reports it.
const lonelyTimeout = 30

// Quiet: the exported constant is unread, but exported names are API.
const (
	DefaultRegion = "us-east"
	regionHeader  = "X-Region"
)

// RegionHeader returns the header the package reads.
func RegionHeader() string {
	return regionHeader
}

// Quiet for shardBits and café: shard.s reads $const_shardBits and
// $const_café through go_asm.h. Quiet for shardStride: shard.s reads it
// through shard.h. Reported for shardMask: shard.s names const_shardMask
// only in a comment.
const (
	shardBits   = 6
	shardLimit  = 64
	shardMask   = 63 // want `^constant shardMask is never read; delete it$`
	café        = 7
	shardStride = 2
)

// shardShift, shardSeed, shardStep, shardLevels, and shardSpan are written
// in shard.s.
func shardShift() uint

func shardSeed() uint

func shardStep() uint

func shardLevels() uint

func shardSpan() uint

// Shards returns the shard count, its shift, and its seed.
func Shards() (int, uint, uint) {
	return shardLimit, shardShift(), shardSeed()
}

// Quiet: constgroup_plan9.go reads workerQuota, and deleting it would break
// the plan9 build.
const (
	MaxWorkers  = 8
	workerQuota = 2
)

// Quiet: shard_plan9.s reads $const_plan9Stride, and no .s file in a linux
// or darwin build does.
const (
	MaxStride   = 16
	plan9Stride = 4
)

// Quiet: Limit's value reads width, even though both names share one spec.
const width, Limit = 4, width + 1

// Code carries a type argument that a constant's type can compute from iota.
type Code[T any] int

// Quiet: Op's type reads iota, so deleting reserved would change Op's type
// from Code[[1]byte] to Code[[0]byte].
const (
	reserved                  = 0
	Op       Code[[iota]byte] = 1
)

// Reported: aliasCopy reads aliasBase, but nothing reads aliasCopy.
const (
	aliasBase = 1
	aliasCopy = aliasBase // want `^constant aliasCopy is never read; delete it$`
)

// Quiet for shardDepth: shard.h includes include/shard_depth.h by its path
// from the package directory, and shard.s reads the DEPTH it defines. Quiet
// for shardWidth: shard.s reads WIDTH from shard.hpp.
const (
	MaxShards  = 128
	shardDepth = 3
	shardWidth = 5
)

// ShardLayout returns the shard tree depth and the width of each level.
func ShardLayout() (uint, uint) {
	return shardLevels(), shardSpan()
}
