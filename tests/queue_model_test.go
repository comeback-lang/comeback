package tests

import (
	"fmt"
	"testing"
)

// This file is a model of the queue of a worker, as put, take and steal in runtime/sched.cb use it,
// and the test walks every order in which their steps can come. Each goroutine that is put into it
// has to come out once: from its owner, from one of two others who steal, or at the end, when it is
// still there. A step is one atomic operation.

const (
	queuePlaces     = 4 // of the queue, a power of two; the numbers of the places go to twice that
	queueGoroutines = 6
	queueThieves    = 2
)

// The ends of a queue in one word, as in the program: the number of the oldest goroutine, how often
// something was taken, and the number of the next one that comes. Each has three bits here, and the
// count begins so high that it goes over its end.
type queueEnds uint16

const (
	endsMore  queueEnds = 1 << 6
	endsTaken queueEnds = 1 << 3
	endsHead  queueEnds = endsTaken - 1
	endsCount queueEnds = endsMore - endsTaken
	endsAll   queueEnds = 1<<9 - 1
	endsFirst queueEnds = endsCount - 2*endsTaken
)

func (e queueEnds) head() uint8 { return uint8(e & endsHead) }

func (e queueEnds) tail() uint8 { return uint8(e >> 6) }

func (e queueEnds) waits() uint8 { return (e.tail() - e.head()) % (2 * queuePlaces) }

// noted counts that something was taken.
func (e queueEnds) noted(mistake queueMistake) queueEnds {
	switch mistake {
	case forgetsWhatWasTaken:
		return e
	case countsIntoTheEnd:
		return (e + endsTaken) & endsAll
	}
	return e&^endsCount | (e+endsTaken)&endsCount
}

func (e queueEnds) without(n uint8, mistake queueMistake) queueEnds {
	return e.noted(mistake)&^endsHead | queueEnds((e.head()+n)%(2*queuePlaces))
}

type thief struct {
	at     uint8 // the step of steal that comes next
	seen   queueEnds
	now    queueEnds
	i      uint8
	copied [queuePlaces]uint8
}

type queueState struct {
	ends    queueEnds
	places  [queuePlaces]uint8
	thieves [queueThieves]thief
	// The owner.
	step   uint8 // of what it does, one letter after the other
	middle uint8 // of the step
	seen   queueEnds
	got    uint8
	next   uint8                  // how many goroutines it has put
	out    [queueGoroutines]uint8 // how often each has come out
}

// The mistakes that the test plants.
type queueMistake int

const (
	noQueueMistake queueMistake = iota
	stealsWithoutLooking
	forgetsWhatWasTaken
	copiesOnce
	putsBeforeItWrites
	countsIntoTheEnd
)

// owner carries out the next step of the owner: p puts a goroutine, o takes the oldest one, n takes
// the newest.
func (s *queueState) owner(text string, mistake queueMistake) bool {
	if int(s.step) == len(text) {
		return false
	}
	done := false
	switch op := text[s.step]; {
	case s.middle == 0:
		s.seen = s.ends
		s.middle = 1
		done = op == 'p' && s.seen.waits() == queuePlaces || op != 'p' && s.seen.waits() == 0
	case op == 'p':
		if (s.middle == 1) != (mistake == putsBeforeItWrites) {
			s.places[s.seen.tail()%queuePlaces] = s.next + 1
		} else {
			s.ends = (s.ends + endsMore) & endsAll
		}
		if s.middle++; s.middle == 3 {
			s.next++
			done = true
		}
	case s.middle == 1:
		at := s.seen.head()
		if op == 'n' {
			at = s.seen.tail() + 2*queuePlaces - 1
		}
		s.got = s.places[at%queuePlaces]
		s.middle = 2
	case s.ends != s.seen:
		s.middle = 0 // once more
	default:
		if op == 'o' {
			s.ends = s.ends.without(1, mistake)
		} else {
			s.ends = (s.ends.noted(mistake) - endsMore) & endsAll
		}
		if s.got == 0 {
			return false // a place that nobody has written: walkQueue says so
		}
		s.out[s.got-1]++
		done = true
	}
	if done {
		s.step, s.middle, s.seen, s.got = s.step+1, 0, 0, 0
	}
	return true
}

// steals carries out the next step of a thief, which steals once.
func (s *queueState) steals(k int, mistake queueMistake) bool {
	t := &s.thieves[k]
	n := t.seen.waits() - t.seen.waits()/2
	switch t.at {
	case 0:
		*t = thief{at: 1, seen: s.ends, now: s.ends}
		if t.seen.waits() == 0 {
			t.at = 4
		}
	case 1:
		t.copied[t.i] = s.places[(t.seen.head()+t.i)%queuePlaces]
		if t.i++; t.i == n {
			t.at = 2
		}
	case 2:
		if s.ends != t.now && mistake != stealsWithoutLooking {
			t.at = 3
			break
		}
		s.ends = s.ends.without(n, mistake)
		for _, g := range t.copied[:n] {
			if g != 0 {
				s.out[g-1]++
			}
		}
		t.at = 4
	case 3:
		t.now, t.at = s.ends, 2
		if (t.now^t.seen)&(endsHead|endsCount) != 0 {
			t.at = 0
			if mistake == copiesOnce && t.now.waits() > 0 {
				t.at, t.seen = 2, t.now
			}
		}
	default:
		return false
	}
	if t.at == 4 {
		*t = thief{at: 4}
	}
	return true
}

// walkQueue goes through every state that can be reached, and returns how many there are and what is
// wrong with one of them.
func walkQueue(text string, mistake queueMistake) (int, string) {
	first := queueState{ends: endsFirst}
	seen := map[queueState]bool{first: true}
	for todo := []queueState{first}; len(todo) > 0; {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		moved := false
		for who := range 1 + queueThieves {
			next := s
			if who == 0 && !next.owner(text, mistake) || who > 0 && !next.steals(who-1, mistake) {
				continue
			}
			moved = true
			if !seen[next] {
				seen[next] = true
				todo = append(todo, next)
			}
		}
		if moved {
			continue
		}
		for i := range min(s.ends.waits(), queuePlaces) {
			if g := s.places[(s.ends.head()+i)%queuePlaces]; g != 0 {
				s.out[g-1]++
			}
		}
		for g := range s.next {
			if s.out[g] != 1 {
				return len(seen), fmt.Sprintf("goroutine %d of %d has come out %d times", g+1, s.next, s.out[g])
			}
		}
	}
	return len(seen), ""
}

var queuePrograms = []string{"ppppoo", "pppnpnpo", "ppnnppon", "ppopopop", "pnpnpnpo", "pppponpp"}

// TestEachGoroutineLeavesTheQueueOnce walks the model of the queue.
func TestEachGoroutineLeavesTheQueueOnce(t *testing.T) {
	all := 0
	for _, text := range queuePrograms {
		states, wrong := walkQueue(text, noQueueMistake)
		all += states
		t.Logf("%s: %d states", text, states)
		if wrong != "" {
			t.Errorf("%s: %s", text, wrong)
		}
	}
	if all < 10000 {
		t.Errorf("the model has only %d states, so it walks less than it did", all)
	}
}

// TestTheModelOfTheQueueFindsMistakes: with a part left out that the queue needs, a goroutine is
// lost or comes out twice.
func TestTheModelOfTheQueueFindsMistakes(t *testing.T) {
	for mistake, name := range map[queueMistake]string{
		stealsWithoutLooking: "who steals does not look whether somebody was faster",
		forgetsWhatWasTaken:  "nothing says how often something was taken",
		copiesOnce:           "who steals keeps what it has copied, though something was taken since",
		putsBeforeItWrites:   "the end is moved before the place is written",
		countsIntoTheEnd:     "the count goes on into the end when it is full",
	} {
		found := ""
		for _, text := range queuePrograms {
			if _, wrong := walkQueue(text, mistake); wrong != "" && found == "" {
				found = text + ": " + wrong
			}
		}
		t.Logf("%s: %s", name, found)
		if found == "" {
			t.Errorf("the model does not find it when %s", name)
		}
	}
}
