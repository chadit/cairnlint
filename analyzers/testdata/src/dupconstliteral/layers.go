package dupconstliteral

// layer0 through layer24 are aliases, so go/types builds each interface's
// type set once and skips the cycle check it runs on named types. Each
// layer embeds two interfaces over the layer below, so a type-set walk that
// does not reuse computed sets visits layer0 2^24 times.
type layer0 = interface{ ~[]string }

type left1 = interface{ layer0 }

type right1 = interface{ layer0 }

type layer1 = interface {
	left1
	right1
}

type left2 = interface{ layer1 }

type right2 = interface{ layer1 }

type layer2 = interface {
	left2
	right2
}

type left3 = interface{ layer2 }

type right3 = interface{ layer2 }

type layer3 = interface {
	left3
	right3
}

type left4 = interface{ layer3 }

type right4 = interface{ layer3 }

type layer4 = interface {
	left4
	right4
}

type left5 = interface{ layer4 }

type right5 = interface{ layer4 }

type layer5 = interface {
	left5
	right5
}

type left6 = interface{ layer5 }

type right6 = interface{ layer5 }

type layer6 = interface {
	left6
	right6
}

type left7 = interface{ layer6 }

type right7 = interface{ layer6 }

type layer7 = interface {
	left7
	right7
}

type left8 = interface{ layer7 }

type right8 = interface{ layer7 }

type layer8 = interface {
	left8
	right8
}

type left9 = interface{ layer8 }

type right9 = interface{ layer8 }

type layer9 = interface {
	left9
	right9
}

type left10 = interface{ layer9 }

type right10 = interface{ layer9 }

type layer10 = interface {
	left10
	right10
}

type left11 = interface{ layer10 }

type right11 = interface{ layer10 }

type layer11 = interface {
	left11
	right11
}

type left12 = interface{ layer11 }

type right12 = interface{ layer11 }

type layer12 = interface {
	left12
	right12
}

type left13 = interface{ layer12 }

type right13 = interface{ layer12 }

type layer13 = interface {
	left13
	right13
}

type left14 = interface{ layer13 }

type right14 = interface{ layer13 }

type layer14 = interface {
	left14
	right14
}

type left15 = interface{ layer14 }

type right15 = interface{ layer14 }

type layer15 = interface {
	left15
	right15
}

type left16 = interface{ layer15 }

type right16 = interface{ layer15 }

type layer16 = interface {
	left16
	right16
}

type left17 = interface{ layer16 }

type right17 = interface{ layer16 }

type layer17 = interface {
	left17
	right17
}

type left18 = interface{ layer17 }

type right18 = interface{ layer17 }

type layer18 = interface {
	left18
	right18
}

type left19 = interface{ layer18 }

type right19 = interface{ layer18 }

type layer19 = interface {
	left19
	right19
}

type left20 = interface{ layer19 }

type right20 = interface{ layer19 }

type layer20 = interface {
	left20
	right20
}

type left21 = interface{ layer20 }

type right21 = interface{ layer20 }

type layer21 = interface {
	left21
	right21
}

type left22 = interface{ layer21 }

type right22 = interface{ layer21 }

type layer22 = interface {
	// Both branches contribute the same term to the union.
	left22 | right22
}

type left23 = interface{ layer22 }

type right23 = interface{ layer22 }

type layer23 = interface {
	left23
	right23
}

type left24 = interface{ layer23 }

type right24 = interface{ layer23 }

type layer24 = interface {
	// Reuse layer23 after it intersects the shared union.
	left24 | right24
}

// layeredBatch reports, since T's elements are strings in every build.
func layeredBatch[T layer24]() T {
	return T{"note-ready"} // want `string literal "note-ready" duplicates constant noteReady`
}

// layeredTag infers T from batch through layer24, and S apart from it.
func layeredTag[T layer24, S ~string](batch T, tag S) S {
	return tag
}

// layeredTagNow reports, since S is a string in every build.
func layeredTagNow() string {
	return layeredTag([]string{}, "note-ready") // want `string literal "note-ready" duplicates constant noteReady`
}
