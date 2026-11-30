package agentloneimpl_test

import ali "agentloneimpl"

// localSub re-declares Subscriber here by embedding it through an aliased
// import, and subDouble gets it from localSub.
type localSub interface {
	ali.Subscriber
}

// subDouble covers Subscriber through localSub.
type subDouble struct {
	localSub
}
