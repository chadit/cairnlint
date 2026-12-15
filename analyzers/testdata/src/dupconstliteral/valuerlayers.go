package dupconstliteral

// valuerLayer0 through valuerLayer33 are aliases. Each layer embeds the one
// below twice, directly and through a twin, so a walk of the interfaces that
// supply Value visits valuerLayer0 2^33 times unless it skips a repeat.
type valuerLayer0 = interface{ Value() string }

type valuerTwin1 = interface{ valuerLayer0 }

type valuerLayer1 = interface {
	valuerLayer0
	valuerTwin1
}

type valuerTwin2 = interface{ valuerLayer1 }

type valuerLayer2 = interface {
	valuerLayer1
	valuerTwin2
}

type valuerTwin3 = interface{ valuerLayer2 }

type valuerLayer3 = interface {
	valuerLayer2
	valuerTwin3
}

type valuerTwin4 = interface{ valuerLayer3 }

type valuerLayer4 = interface {
	valuerLayer3
	valuerTwin4
}

type valuerTwin5 = interface{ valuerLayer4 }

type valuerLayer5 = interface {
	valuerLayer4
	valuerTwin5
}

type valuerTwin6 = interface{ valuerLayer5 }

type valuerLayer6 = interface {
	valuerLayer5
	valuerTwin6
}

type valuerTwin7 = interface{ valuerLayer6 }

type valuerLayer7 = interface {
	valuerLayer6
	valuerTwin7
}

type valuerTwin8 = interface{ valuerLayer7 }

type valuerLayer8 = interface {
	valuerLayer7
	valuerTwin8
}

type valuerTwin9 = interface{ valuerLayer8 }

type valuerLayer9 = interface {
	valuerLayer8
	valuerTwin9
}

type valuerTwin10 = interface{ valuerLayer9 }

type valuerLayer10 = interface {
	valuerLayer9
	valuerTwin10
}

type valuerTwin11 = interface{ valuerLayer10 }

type valuerLayer11 = interface {
	valuerLayer10
	valuerTwin11
}

type valuerTwin12 = interface{ valuerLayer11 }

type valuerLayer12 = interface {
	valuerLayer11
	valuerTwin12
}

type valuerTwin13 = interface{ valuerLayer12 }

type valuerLayer13 = interface {
	valuerLayer12
	valuerTwin13
}

type valuerTwin14 = interface{ valuerLayer13 }

type valuerLayer14 = interface {
	valuerLayer13
	valuerTwin14
}

type valuerTwin15 = interface{ valuerLayer14 }

type valuerLayer15 = interface {
	valuerLayer14
	valuerTwin15
}

type valuerTwin16 = interface{ valuerLayer15 }

type valuerLayer16 = interface {
	valuerLayer15
	valuerTwin16
}

type valuerTwin17 = interface{ valuerLayer16 }

type valuerLayer17 = interface {
	valuerLayer16
	valuerTwin17
}

type valuerTwin18 = interface{ valuerLayer17 }

type valuerLayer18 = interface {
	valuerLayer17
	valuerTwin18
}

type valuerTwin19 = interface{ valuerLayer18 }

type valuerLayer19 = interface {
	valuerLayer18
	valuerTwin19
}

type valuerTwin20 = interface{ valuerLayer19 }

type valuerLayer20 = interface {
	valuerLayer19
	valuerTwin20
}

type valuerTwin21 = interface{ valuerLayer20 }

type valuerLayer21 = interface {
	valuerLayer20
	valuerTwin21
}

type valuerTwin22 = interface{ valuerLayer21 }

type valuerLayer22 = interface {
	valuerLayer21
	valuerTwin22
}

type valuerTwin23 = interface{ valuerLayer22 }

type valuerLayer23 = interface {
	valuerLayer22
	valuerTwin23
}

type valuerTwin24 = interface{ valuerLayer23 }

type valuerLayer24 = interface {
	valuerLayer23
	valuerTwin24
}

type valuerTwin25 = interface{ valuerLayer24 }

type valuerLayer25 = interface {
	valuerLayer24
	valuerTwin25
}

type valuerTwin26 = interface{ valuerLayer25 }

type valuerLayer26 = interface {
	valuerLayer25
	valuerTwin26
}

type valuerTwin27 = interface{ valuerLayer26 }

type valuerLayer27 = interface {
	valuerLayer26
	valuerTwin27
}

type valuerTwin28 = interface{ valuerLayer27 }

type valuerLayer28 = interface {
	valuerLayer27
	valuerTwin28
}

type valuerTwin29 = interface{ valuerLayer28 }

type valuerLayer29 = interface {
	valuerLayer28
	valuerTwin29
}

type valuerTwin30 = interface{ valuerLayer29 }

type valuerLayer30 = interface {
	valuerLayer29
	valuerTwin30
}

type valuerTwin31 = interface{ valuerLayer30 }

type valuerLayer31 = interface {
	valuerLayer30
	valuerTwin31
}

type valuerTwin32 = interface{ valuerLayer31 }

type valuerLayer32 = interface {
	valuerLayer31
	valuerTwin32
}

type valuerTwin33 = interface{ valuerLayer32 }

type valuerLayer33 = interface {
	valuerLayer32
	valuerTwin33
}

// layeredValuerReady reports: Value returns a string in every build.
func layeredValuerReady(source valuerLayer33) bool {
	return source.Value() == "label-ready" // want `string literal "label-ready" duplicates constant labelReady`
}
