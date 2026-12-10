package barechanreceive

import "testing"

// Each alias embeds the one before it twice, so every link admits only chan
// error, and expanding every embedding again would reach sharedChan0 2^30
// times. Aliases keep go/types from walking the chain once per embedding, as
// it does for defined types.
type (
	sharedChan0 = interface{ ~chan error }
	sharedChan1 = interface {
		sharedChan0
		sharedChan0
	}
	sharedChan2 = interface {
		sharedChan1
		sharedChan1
	}
	sharedChan3 = interface {
		sharedChan2
		sharedChan2
	}
	sharedChan4 = interface {
		sharedChan3
		sharedChan3
	}
	sharedChan5 = interface {
		sharedChan4
		sharedChan4
	}
	sharedChan6 = interface {
		sharedChan5
		sharedChan5
	}
	sharedChan7 = interface {
		sharedChan6
		sharedChan6
	}
	sharedChan8 = interface {
		sharedChan7
		sharedChan7
	}
	sharedChan9 = interface {
		sharedChan8
		sharedChan8
	}
	sharedChan10 = interface {
		sharedChan9
		sharedChan9
	}
	sharedChan11 = interface {
		sharedChan10
		sharedChan10
	}
	sharedChan12 = interface {
		sharedChan11
		sharedChan11
	}
	sharedChan13 = interface {
		sharedChan12
		sharedChan12
	}
	sharedChan14 = interface {
		sharedChan13
		sharedChan13
	}
	sharedChan15 = interface {
		sharedChan14
		sharedChan14
	}
	sharedChan16 = interface {
		sharedChan15
		sharedChan15
	}
	sharedChan17 = interface {
		sharedChan16
		sharedChan16
	}
	sharedChan18 = interface {
		sharedChan17
		sharedChan17
	}
	sharedChan19 = interface {
		sharedChan18
		sharedChan18
	}
	sharedChan20 = interface {
		sharedChan19
		sharedChan19
	}
	sharedChan21 = interface {
		sharedChan20
		sharedChan20
	}
	sharedChan22 = interface {
		sharedChan21
		sharedChan21
	}
	sharedChan23 = interface {
		sharedChan22
		sharedChan22
	}
	sharedChan24 = interface {
		sharedChan23
		sharedChan23
	}
	sharedChan25 = interface {
		sharedChan24
		sharedChan24
	}
	sharedChan26 = interface {
		sharedChan25
		sharedChan25
	}
	sharedChan27 = interface {
		sharedChan26
		sharedChan26
	}
	sharedChan28 = interface {
		sharedChan27
		sharedChan27
	}
	sharedChan29 = interface {
		sharedChan28
		sharedChan28
	}
	sharedChan30 = interface {
		sharedChan29
		sharedChan29
	}
)

// Flagged: C's constraint ends the chain above, whose type set is only chan
// error, so C(done) holds the channel done holds and the result sits unread
// while the helper waits on held.
func reportedResultSentThroughSharedConstraintChain[C sharedChan30](t *testing.T) {
	t.Helper()
	held := make(chan struct{})
	srv := newFakeServer(func() { close(held) })
	done := make(chan error, resultSlots)
	go func() {
		C(done) <- fetch(srv)
	}()
	<-held // want `receive both in one select$`
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestSharedConstraintHelperRuns(t *testing.T) {
	reportedResultSentThroughSharedConstraintChain[chan error](t)
}
