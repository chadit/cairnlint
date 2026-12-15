package dupconstliteral

// dispatchReady is a string in every build.
const dispatchReady string = "dispatch-ready"

// dispatch infers T from value alone, since workers has a concrete type.
func dispatch[T any](value T, workers int) {}

// dispatchNow reports: dispatchWorkers differs by build, yet it fills an int
// parameter, so it cannot change the T the call infers from the literal.
func dispatchNow() {
	dispatch("dispatch-ready", dispatchWorkers) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// dispatchLabels holds a string in every slot.
var dispatchLabels [10]string

// labelSlotNow reports: dispatchWorkers differs by build, yet it only picks
// the slot, and the array alone decides that the slot holds a string.
func labelSlotNow() {
	dispatchLabels[dispatchWorkers] = "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// listSlotReady keeps its literal: outside linux, labelList holds Phases.
func listSlotReady() {
	labelList[dispatchWorkers] = "label-ready"
}

// fillList infers E from both arguments, items through the constraint on S.
func fillList[S ~[]E, E any](items S, value E) {}

// fillReady keeps its literal: outside linux, labelList holds Phases, so E is
// a Phase, which labelReady cannot fill.
func fillReady() {
	fillList(labelList, "label-ready")
}

// countReadyNow reports: dispatchWorkers differs by build, yet it only fills
// a value of a literal that writes out map[string]int, so counts takes string
// keys in every build.
func countReadyNow() int {
	counts := map[string]int{"seen": dispatchWorkers}

	return counts["dispatch-ready"] // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// countMadeNow reports: dispatchWorkers differs by build, yet it only sets
// the capacity, and make returns the map[string]int its first argument names
// in every build.
func countMadeNow() int {
	counts := make(map[string]int, dispatchWorkers)
	counts["label-ready"]++ // want `string literal "label-ready" duplicates constant labelReady`

	return len(counts)
}

// emitPair infers A and B apart, since no constraint ties them together.
func emitPair[A, B any](first A, second B) {}

// emitPairNow reports: dispatchWorkers differs by build, yet it only fills B,
// and Go infers A from the literal alone.
func emitPairNow() {
	emitPair("dispatch-ready", dispatchWorkers) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// apply infers A and B apart, unless the function passed as f ties them.
func apply[A, B any](value A, fallback B, f func(A) B) {}

// identity joins A and B when passed to apply, since its T fills both.
func identity[T any](value T) T {
	return value
}

// convert leaves A and B apart when passed to apply, since T fills only A.
func convert[T, U any](value T) U {
	var zero U

	return zero
}

// applyReady keeps its literal: identity ties A to B, and outside linux label
// is a Phase, which labelReady cannot fill.
func applyReady() {
	apply("label-ready", label, identity)
}

// convertReadyNow reports: dispatchWorkers differs by build, yet convert ties
// it only to B, and Go infers A from the literal alone.
func convertReadyNow() {
	apply("dispatch-ready", dispatchWorkers, convert) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// Mapper names the callback shape applyMapped takes.
type Mapper[A, B any] func(A) B

// applyMapped infers A and B apart, unless the function passed as f ties
// them. Go unifies Mapper with that function through its func(A) B.
func applyMapped[A, B any](value A, fallback B, f Mapper[A, B]) {}

// convertMappedReadyNow reports: dispatchWorkers differs by build, yet
// convert ties it only to B through Mapper's func(A) B, and Go infers A from
// the literal alone.
func convertMappedReadyNow() {
	applyMapped("dispatch-ready", dispatchWorkers, convert) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// applyMappedReady keeps its literal: identity ties A to B through Mapper's
// func(A) B, and outside linux label is a Phase, which labelReady cannot fill.
func applyMappedReady() {
	applyMapped("label-ready", label, identity)
}

// both infers A and B apart, even when one generic function fills f and g.
func both[A, B any](first A, second B, f func(A) A, g func(B) B) (A, B) {
	return f(first), g(second)
}

// bothReadyNow reports: identity fills f and g, yet Go gives each argument its
// own T, so dispatchWorkers only reaches B, and Go infers A from the literal.
func bothReadyNow() {
	both("dispatch-ready", dispatchWorkers, identity, identity) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// slicedReadyNow reports: a slice of name is a string whatever bound
// dispatchWorkers gives it.
func slicedReadyNow(name string) bool {
	return name[dispatchWorkers:] == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// slicedLabelReady keeps its literal: label is a Phase outside linux, and so
// is any slice of it.
func slicedLabelReady() bool {
	return label[dispatchWorkers:] == "label-ready"
}

// instantiatedReadyNow reports: convert[int, string] writes U out as a string,
// so dispatchWorkers fills only T and cannot change the result.
func instantiatedReadyNow() bool {
	return convert[int, string](dispatchWorkers) == "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// zero writes R out at every call, while V comes from its argument.
func zero[R, V any](value V) R {
	var result R

	return result
}

// zeroReadyNow reports: zero[string] writes R out as a string, so
// dispatchWorkers fills only V and cannot change the result.
func zeroReadyNow() bool {
	return zero[string](dispatchWorkers) == "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// first returns name, so only the arguments that fill A decide its result.
func first[A, B any](name A, workers B) A {
	return name
}

// firstReadyNow reports: dispatchWorkers differs by build, yet it only fills
// B, and the result takes A from name alone.
func firstReadyNow(name string) bool {
	return first(name, dispatchWorkers) == "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// firstLabelReady keeps its literal: label fills A, the result type, and is a
// Phase outside linux, which labelReady cannot match.
func firstLabelReady() bool {
	return first(label, dispatchWorkers) == "label-ready"
}

// echo returns its value, so B, which the call infers, is the result type.
func echo[A, B any](value B) B {
	return value
}

// echoReady keeps its literal: echo[int] infers B from label, a Phase outside
// linux, which labelReady cannot match.
func echoReady() bool {
	return echo[int](label) == "label-ready"
}

// bothValueReadyNow reports: value takes A, which Go infers from name alone,
// and dispatchWorkers fills only B, the result the blank identifier drops.
func bothValueReadyNow(name string) bool {
	value, _ := both(name, dispatchWorkers, identity, identity)

	return value == "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// bothSecondReady keeps its literal: value takes B, which Go infers from
// label, a Phase outside linux, which labelReady cannot match.
func bothSecondReady(name string) bool {
	_, value := both(name, label, identity, identity)

	return value == "label-ready"
}

// pick returns value, so what fills value decides its result type.
func pick[T any](_ int, value T) T {
	return value
}

// countedName returns a count and a string in every build.
func countedName() (int, string) {
	return len(dispatchLabels), dispatchLabels[0]
}

// pickedNameReadyNow reports: countedName's second result fills value, and it
// is a string in every build.
func pickedNameReadyNow() bool {
	return pick(countedName()) == "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// pickedLabelReady keeps its literal: Go passes pickCounted's second result
// to value, and it is a Phase outside linux, which labelReady cannot match.
func pickedLabelReady() bool {
	return pick(pickCounted()) == "label-ready"
}

// pickedBothReadyNow reports: both's second result fills value, and Go infers
// its B from name alone, while dispatchWorkers fills only the first result,
// which the int parameter takes.
func pickedBothReadyNow(name string) bool {
	return pick(both(dispatchWorkers, name, identity, identity)) == "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// pickedBothLabelReady keeps its literal: both's second result fills value,
// and Go infers its B from label, a Phase outside linux, which labelReady
// cannot match.
func pickedBothLabelReady() bool {
	return pick(both(dispatchWorkers, label, identity, identity)) == "label-ready"
}

// pickBox has a generic method that a method expression can pass a receiver
// and a value to, one from each result of a multi-value call.
type pickBox struct{}

// pick returns value, so what fills value decides its result type.
func (pickBox) pick[T any](value T) T {
	return value
}

// boxedReadyNow reports: the method expression takes both's first result as
// its receiver, so dispatchBox, declared per build, never fills value, and T
// comes from name alone.
func boxedReadyNow(name string) bool {
	return pickBox.pick(both(dispatchBox, name, identity, identity)) == "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// boxedLabelReady keeps its literal: value takes boxedLabel's second result,
// a Phase outside linux, which labelReady cannot match.
func boxedLabelReady() bool {
	return pickBox.pick(boxedLabel()) == "label-ready"
}

// spread fills every result from first, so each result of a spread call fills
// the one group of the call around it, and reading each result's arguments
// again would multiply the walk at every level.
func spread[T any](first, second, third, fourth T) (T, T, T, T) {
	return first, first, first, first
}

// gather returns first, so its one group takes all four spread results.
func gather[T any](first, second, third, fourth T) T {
	return first
}

// spreadReadyNow reports: every level of spread infers T from name alone, and
// the walk reads each nested call once however many results feed it.
func spreadReadyNow(name string) bool {
	return gather(spread(spread(spread(spread(spread(spread(spread(spread(spread(spread(spread(spread(spread(spread(spread(spread(name, name, name, name))))))))))))))))) == "dispatch-ready" // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// applyBuilt infers A and B apart, unless the function passed as f ties them
// through buildMapper, which each build defines its own way.
func applyBuilt[A, B any](value A, fallback B, f buildMapper[A, B]) A { return value }

// applyBuiltReady keeps its literal: in linux builds identity ties only A,
// which takes a string from the literal, yet outside linux buildMapper's
// func(A) B ties A to label, a Phase, which labelReady cannot fill.
func applyBuiltReady() {
	applyBuilt("label-ready", label, identity)
}

// convertBox has a generic method that a method expression passes on as a
// function value, receiver first.
type convertBox struct{}

// convert leaves T and U apart, since T fills only the parameter.
func (convertBox) convert[T, U any](value T) U {
	var zero U

	return zero
}

// applyMethod infers A and B apart, unless the function passed as f ties them.
func applyMethod[A, B any](value A, fallback B, f func(convertBox, A) B) {}

// methodReadyNow reports: convertBox.convert takes its receiver first, so its
// T lines up with A and its U with B, and dispatchWorkers, declared per build,
// fills only B.
func methodReadyNow() {
	applyMethod("dispatch-ready", dispatchWorkers, convertBox.convert) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

func builtReplacements() {
	applyBuilt("phase-stopped", label, identity) // want `string literal "phase-stopped" duplicates constant phaseStopped`
	// An explicit A keeps its type in both builds.
	applyBuilt[string]("dispatch-ready", dispatchReady, identity) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// Outside linux, the callback fixes the fallback's type to Mode.
func builtModeFallback() {
	applyBuilt(modeDebug, "label-ready", identity[Mode])
}

func builtResultReady() bool {
	return applyBuilt("other", label, identity) == "label-ready"
}

func builtWithoutCallback() {
	applyBuilt("dispatch-ready", dispatchReady, nil) // want `string literal "dispatch-ready" duplicates constant dispatchReady`
}

// takeItems infers T from value alone in linux builds, and from items too
// outside linux, where buildItems is []T.
func takeItems[T any](value T, items buildItems[T]) {}

// takeItemsReady keeps its literal: in linux builds T takes a string from the
// literal, yet outside linux []Mode{} fixes T to Mode, which labelReady
// cannot fill.
func takeItemsReady() {
	takeItems("label-ready", []Mode{})
}

// An untyped nil gives inference nothing, so T is a string in both builds.
func takeItemsWithoutItems() {
	takeItems("label-ready", nil) // want `string literal "label-ready" duplicates constant labelReady`
}

// takeItemLists names itemList below the top of a parameter type, where Go
// unifies exactly yet still sees through an alias to the build's definition.
func takeItemLists[T any](value T, lists []itemList[T]) {}

// takeItemListsReady keeps its literal: in linux builds T takes a string from
// the literal, yet outside linux [][]Mode{} fixes T to Mode, which labelReady
// cannot fill.
func takeItemListsReady() {
	takeItemLists("label-ready", [][]Mode{})
}

// An untyped nil gives inference nothing, so T is a string in both builds.
func takeItemListsWithoutLists() {
	takeItemLists("label-ready", nil) // want `string literal "label-ready" duplicates constant labelReady`
}

// itemLists is defined in every build, but its underlying type names
// itemList, which each build aliases differently.
type itemLists[T any] []itemList[T]

// takeDefinedItemLists names itemList only through the underlying type of
// itemLists, which Go reads when it matches an unnamed argument.
func takeDefinedItemLists[T any](value T, lists itemLists[T]) {}

// takeDefinedItemListsReady keeps its literal: in linux builds T takes a
// string from the literal, yet outside linux [][]Mode{} fixes T to Mode,
// which labelReady cannot fill.
func takeDefinedItemListsReady() {
	takeDefinedItemLists("label-ready", [][]Mode{})
}

// An untyped nil gives inference nothing, so T is a string in both builds.
func takeDefinedItemListsWithoutLists() {
	takeDefinedItemLists("label-ready", nil) // want `string literal "label-ready" duplicates constant labelReady`
}

// takeValue infers T from value and from the Value method of source's type.
func takeValue[T any](value T, source interface{ Value() T }) {}

// labelSource is defined in every build, but each build declares its Value
// method.
type labelSource struct{}

// takeValueReady keeps its literal: in linux builds labelSource.Value fixes T
// to a string, yet outside linux it fixes T to Phase, which labelReady cannot
// fill.
func takeValueReady() {
	takeValue("label-ready", labelSource{})
}

// stringSource declares Value for every build.
type stringSource struct{}

func (stringSource) Value() string { return "" }

// takeStringValueReady reports: stringSource.Value returns a string in every
// build, so T is a string in both.
func takeStringValueReady() {
	takeValue("label-ready", stringSource{}) // want `string literal "label-ready" duplicates constant labelReady`
}

// takeConstrained infers T from value and from the Value method of the type
// S takes.
func takeConstrained[T any, S interface{ Value() T }](value T, source S) {}

// takeConstrainedReady keeps its literal for the reason takeValueReady does:
// Go unifies labelSource's Value with S's constraint.
func takeConstrainedReady() {
	takeConstrained("label-ready", labelSource{})
}

// takeConstrainedSlice names S only inside a slice.
func takeConstrainedSlice[T any, S interface{ Value() T }](value T, sources []S) {}

// takeConstrainedSliceReady keeps its literal: S is labelSource here too.
func takeConstrainedSliceReady() {
	takeConstrainedSlice("label-ready", []labelSource{})
}

// takeConstrainedStringReady reports: stringSource.Value returns a string in
// every build.
func takeConstrainedStringReady() {
	takeConstrained("label-ready", stringSource{}) // want `string literal "label-ready" duplicates constant labelReady`
}

// labelValuer takes its Value method from platformValuer, which each build
// declares.
type labelValuer interface{ platformValuer }

// takeValuerReady keeps its literal: in linux builds source's Value fixes T to
// a string, yet outside linux it fixes T to Phase.
func takeValuerReady(source labelValuer) {
	takeValue("label-ready", source)
}

// stringValuer declares Value for every build.
type stringValuer interface{ Value() string }

// takeStringValuerReady reports: stringValuer's Value returns a string in
// every build.
func takeStringValuerReady(source stringValuer) {
	takeValue("label-ready", source) // want `string literal "label-ready" duplicates constant labelReady`
}

// phaseSource declares Value for every build.
type phaseSource struct{}

func (phaseSource) Value() Phase { return "" }

// embeddedSource reaches Value through platformEmbed, which each build
// aliases to another struct.
type embeddedSource struct{ platformEmbed }

// takeEmbeddedReady keeps its literal: in linux builds stringSource's Value
// fixes T to a string, yet outside linux phaseSource's fixes T to Phase.
func takeEmbeddedReady() {
	takeValue("label-ready", embeddedSource{})
}

// stringEmbed reaches Value through stringSource in every build.
type stringEmbed struct{ stringSource }

// takeStringEmbedReady reports: the embedded path is the same in every build.
func takeStringEmbedReady() {
	takeValue("label-ready", stringEmbed{}) // want `string literal "label-ready" duplicates constant labelReady`
}

// phaseValuer declares a Value that returns a Phase in every build.
type phaseValuer interface{ Value() Phase }

// aliasValuer takes Value from platformValuerAlias, which each build aliases
// to another shared interface.
type aliasValuer interface{ platformValuerAlias }

// aliasValuerReady keeps its literal: outside linux source's Value returns a
// Phase, which labelReady cannot match.
func aliasValuerReady(source aliasValuer) bool {
	return source.Value() == "label-ready"
}

// takeAliasValuerReady keeps its literal: in linux builds source's Value fixes
// T to a string, yet outside linux it fixes T to Phase.
func takeAliasValuerReady(source aliasValuer) {
	takeValue("label-ready", source)
}

// heldValuer reaches Value through aliasValuer, which embeds an alias each
// build defines differently.
type heldValuer struct{ aliasValuer }

// heldValuerReady keeps its literal: outside linux held's Value returns a
// Phase, which labelReady cannot match.
func heldValuerReady(held heldValuer) bool {
	return held.Value() == "label-ready"
}

// sharedValuer is stringValuer in every build.
type sharedValuer = stringValuer

// sharedAliasValuer takes Value from sharedValuer in every build.
type sharedAliasValuer interface{ sharedValuer }

// sharedAliasValuerReady reports: sharedValuer's Value returns a string in
// every build.
func sharedAliasValuerReady(source sharedAliasValuer) bool {
	return source.Value() == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// pinnedValuer declares Value itself, and platformRepeatValuer repeats it in
// linux builds only.
type pinnedValuer interface {
	platformRepeatValuer
	Value() string
}

// pinnedValuerReady reports: pinnedValuer's own Value returns a string in
// every build.
func pinnedValuerReady(source pinnedValuer) bool {
	return source.Value() == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}

// takePinnedValuerReady reports: pinnedValuer's own Value fixes T to a string
// in every build.
func takePinnedValuerReady(source pinnedValuer) {
	takeValue("label-ready", source) // want `string literal "label-ready" duplicates constant labelReady`
}

// takeValues infers T from value and from the slice source's Value returns.
func takeValues[T any](value T, source interface{ Value() []T }) {}

// listValuer declares Value itself, yet itemList[string] is []Mode in linux
// builds, where platformModeListValuer repeats Value, and []string elsewhere.
type listValuer interface {
	platformModeListValuer
	Value() itemList[string]
}

// takeListValuerDebug keeps its literal: in linux builds source's Value fixes
// T to Mode, yet outside linux it fixes T to a string, which modeDebug cannot
// fill.
func takeListValuerDebug(source listValuer) {
	takeValues("mode-debug", source)
}

// takeValueLists infers T from value and from the slices source's Value
// returns.
func takeValueLists[T any](value T, source interface{ Value() [][]T }) {}

// nestedListValuer's Value names itemList[string] inside a slice, where
// unification still sees through the alias.
type nestedListValuer interface{ Value() []itemList[string] }

// takeNestedListValuerDebug keeps its literal: source's Value returns [][]Mode
// in linux builds and [][]string elsewhere.
func takeNestedListValuerDebug(source nestedListValuer) {
	takeValueLists("mode-debug", source)
}

// lookupReady reports: Go assigns the literal to Lookup's string parameter,
// so the labelNames result each build declares differently cannot refuse it.
func lookupReady(s interface{ Lookup(string) labelNames }) {
	s.Lookup("label-ready") // want `string literal "label-ready" duplicates constant labelReady`
}

// labelLookup takes Lookup from platformLookup, which each build aliases to
// an interface with another parameter type.
type labelLookup interface{ platformLookup }

// labelLookupReady keeps its literal: outside linux Lookup takes a Phase,
// which labelReady cannot fill.
func labelLookupReady(source labelLookup) {
	source.Lookup("label-ready")
}

// stringLookup's Lookup takes a plain string in every build.
type stringLookup interface{ Lookup(string) }

// phaseLookup's Lookup takes a Phase in every build.
type phaseLookup interface{ Lookup(Phase) }
