package tests

import (
	"crypto/sha256"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"unsafe"
)

// This file is a model of how the workers of runtime/sched.cb sleep and wake each other, and the
// test walks every order in which their steps can come. No goroutine may be left in a queue while
// a worker sleeps: such a program stands still, and no run of it can be counted on to show that.
// Where every goroutine waits for another one the program ends with a report. It must not be missing
// then, whichever worker is the last one awake, and must not come as long as a goroutine can run. A
// goroutine that is pinned runs on its own thread and on no other, and shares it with nobody. And
// the program ends for want of a thread only where there is none.
//
// A step is one atomic operation of the scheduler, or one section under a lock. The places have the
// names of the functions they stand in. What only decides how fast the scheduler is, such as how
// many workers search at a time and in which order, is left open, so every way of doing it is
// walked. When sched.cb changes in one of these functions, the model has to be changed with it.

// The places at which a worker can stand.
const (
	noThread  uint8 = iota // it has none: nobody has woken it yet, or its thread has ended
	running                // the goroutine carries out its next step
	putting                // launch: put
	ready1                 // ready, for one that is pinned: takesPlace reads s.both
	ready2                 // ready: takesPlace reads s.holds
	ready3                 // ready: takesPlace changes s.both, where it is still what was read
	ready4                 // ready: resumes
	lining                 // ready: putAll, for one that is pinned and finds no place
	marking                // waitsInC: s.marks = 1
	marked                 // waitsInC: w.inC = mayWait
	inside                 // the function of C runs, or waits
	back1                  // backFromC: w.inC = 0
	back2                  // backFromC: s.holds - 1
	ownQueue               // take
	shared                 // takeShared
	sharing                // takeShared: what came with the first is put into the own queue
	settling               // settle
	settled                // the next goroutine begins, or loop goes on
	mayStart               // find: whether to search
	searching              // fromOthers, steal
	stolen                 // steal: the end of the own queue
	calming                // calm
	slept1                 // find: w.away = sleeps
	slept2                 // find: s.both + 1
	slept3                 // find: s.searching - 1
	slept4                 // find: w.away from sleeps to awake, since something waits
	slept5                 // find: s.both - 1
	slept6                 // find: s.searching + 1
	sleeping               // sleep
	wake1                  // sought: s.searching is read
	wake2                  // sought: s.both is read
	wake3                  // sought: s.holds is read
	wake4                  // sought: s.searching from 0 to 1
	wake5                  // sought: w.away of one worker after the other
	wake6                  // sought: s.both - 1
	wake7                  // resumes: wake
	wake8                  // resumes, without a thread: w.away = gone
	wake9                  // sought: s.both - oneWorker
	count1                 // countsOne: w.inC of one worker after the other
	count2                 // countsOne: s.holds + 1
	count3                 // countsOne: w.inC from mayWait to counted
	count4                 // countsOne: s.holds - 1
	fill1                  // takesPlace: s.both is read
	fill2                  // takesPlace: s.holds is read
	fill3                  // takesPlace: s.both + oneWorker, where it is still what was read
	nearest                // takePinned, for the first in the queue of all
	fill4                  // spare: w.away of one worker after the other
	fill5                  // resumes: w.away = awake
	fill6                  // resumes: wake
	fill7                  // resumes, without a thread: w.away = gone
	pinned1                // takePinned
	pinned2                // sought: s.searching - 1
	pinned3                // sought: resumes
	none1                  // sought: s.both - oneWorker
	none2                  // sought: s.searching - 1
	none3                  // sought: s.both is read
	none4                  // sought: what it says
	none5                  // sought: s.holds is read
	bound                  // anyRests: s.bound
	rests                  // anyRests: w.away of one worker after the other
	enough                 // sought: s.searching - 1
	trying1                // engage: s.trying from 0 to 1
	trying2                // engage: nap, until a thread may be there
	trying3                // engage: s.trying = 0
	trying4                // engage: s.both is read
	empties1               // emptied: take
	empties2               // emptied: putAll
	retire1                // retires: s.both is read
	retires                // retires: s.holds is read
	retire2                // retires: s.both - oneWorker, where it is still what was read
	retire3                // retires: w.away = retired
	retire4                // retires: s.searching - 1
	apart1                 // apart: w.away = kept, or goes
	apart2                 // apart: s.both - oneWorker
	keeps                  // apart: sleep, until its goroutine is to go on
	parts                  // cb.stack.thread: w.away = gone, and the thread ends
	parted                 // loop: the thread of the first worker stands still for good
	hands1                 // hands: w.away = retired
	hands2                 // hands: resumes
	verify                 // lastAwake: s.both is read again
	minding                // watch: a worker is held up, or no longer, or a place is free
	mind1                  // watch: anyWaits, once s.holds was raised
	dismiss1               // dismisses: w.away = goes
	dismiss2               // dismisses: wake
	shorten1               // shortens: s.slots
	mind2                  // dismisses, shortens: s.searching - 1
	watched                // the program ends here
	look1                  // anyWaits: the queue of all
	look2                  // anyWaits: the queues of the workers
)

// What w.away says.
const (
	isAwake uint8 = iota
	sleeps
	isRetired
	isKept
	isGone
	isGoing
)

// What w.inC says, where it is not 0.
const (
	mayWait uint8 = 1 + iota
	isCounted
)

const (
	modelSlots      = 8 // workers that there can be, and the monitor behind them
	modelGoroutines = 5
	modelRing       = 2 // places in the queue of a worker
	modelAtEnd      = 2 // atEnd
)

// A row holds goroutines in a queue, counted from 1.
type row [modelGoroutines]uint8

func (r *row) size() int {
	n := 0
	for n < len(r) && r[n] != 0 {
		n++
	}
	return n
}

func (r *row) push(g uint8) { r[r.size()] = g }

func (r *row) pop() uint8 { return r.take(0) }

func (r *row) popLast() uint8 { return r.take(r.size() - 1) }

func (r *row) take(at int) uint8 {
	g := r[at]
	copy(r[at:], r[at+1:])
	r[len(r)-1] = 0
	return g
}

// Every field takes a byte, so that a state can be told by its bytes.
type modelWorker struct {
	at       uint8
	runs     uint8 // the goroutine that has the worker
	next     uint8 // the one that was found or started
	before   uint8 // the one that has just left, if it is to run again
	parks    bool  // the one that has just left waits for another one
	leaves   bool  // nextOf was called by leave
	searches bool
	away     uint8
	thread   bool // it has a thread
	woken    bool
	held     bool  // the monitor counts it as one that is held up
	inC      uint8 // whether its goroutine is in a function of C that may wait
	mine     uint8 // the goroutine that is pinned to it
	ends     bool  // the pinned one has ended, and the thread ends with it
	given    uint8 // the one that is on its way to a queue, or to its own worker
	last     bool  // no other worker was awake when this one stopped to count as such
	stale    bool  // s.both has changed since
	count    int8  // how many workers there were, and how many of them asleep, when it read that
	asleep   int8
	i        uint8 // of a walk over the workers
	found    uint8 // spare: a worker without a thread, from 1
	threads  int8  // spare: how many have one
	most     int8  // spare: how many may
	must     bool  // of engage
	tries    bool  // it has set s.trying
	back     uint8 // where engage and lastAwake return to
	from     uint8 // who called anyWaits
	more     row
}

type modelState struct {
	all       row
	queue     [modelSlots]row
	workers   [modelSlots]modelWorker
	slots     int8 // how many of the workers were ever used
	count     int8 // how many workers have a place
	asleep    int8
	searching int8
	holds     int8
	marks     bool // a goroutine was in a function of C that may wait
	trying    bool
	refuses   bool
	threads   int8                   // how many there are
	step      [modelGoroutines]uint8 // how far each goroutine is
	parked    [modelGoroutines]bool  // it waits for another one, on nobody's stack
	signals   [modelGoroutines]int8  // how often it was signalled before it waited
	pin       [modelGoroutines]uint8 // the worker that it is pinned to, from 1
	fault     uint8
	locked    bool // the lock of what they wait at
	reported  bool // a worker ends the program, since every goroutine waits
	early     bool // and one of them can run
	twice     bool // another one does so as well
}

type sleepModel struct {
	places int  // how many are to run at a time
	more   int  // how many threads there can be beside those
	limit  int  // how many threads the system gives, or 0 where there is no limit
	awake  bool // the others are looking for work at the start; else they have no thread yet
	minds  bool // there is a monitor, which sees that a worker is held up
	helps  bool // and it has just found the first one held up, which it is no more
	// What each goroutine does: a number starts that goroutine, y gives the turn away, f computes
	// for ever, h for a while, p waits until it is signalled, A signals goroutine 0, B goroutine 1 and so on, P
	// pins it to its thread and U undoes that, c calls a function of C that waits until the goroutine is
	// signalled, x one that returns after a while, both declared as such that may wait. At the end of the
	// text it ends.
	program []string
	mistake string
}

func (m *sleepModel) room() int8 { return int8(m.places + m.more) }

// monitor returns the place of the monitor among the workers.
func (m *sleepModel) monitor() int { return m.places + m.more + modelAtEnd }

// wanted returns how many workers are to run goroutines now.
func (m *sleepModel) wanted(s *modelState) int8 { return int8(m.places) + s.holds }

func (m *sleepModel) tooMany(s *modelState) bool { return s.count > m.wanted(s) }

// changes notes that s.both is another one.
func (s *modelState) changes() {
	for i := range s.workers {
		s.workers[i].stale = s.workers[i].stale || s.workers[i].last
	}
}

// becomes changes how many have a place and how many of them sleep, and notes what the worker sees that did it.
func (s *modelState) becomes(w *modelWorker, count int8, asleep int8) {
	s.changes()
	s.count += count
	s.asleep += asleep
	w.notes(s)
}

// notes has a worker know what s.both says, and whether it changes.
func (w *modelWorker) notes(s *modelState) {
	w.last, w.stale, w.count, w.asleep = s.count == s.asleep, false, s.count, s.asleep
}

// starts has the thread of a worker begin, and reports whether the system gives one.
func (m *sleepModel) starts(s *modelState, i uint8) bool {
	if m.limit != 0 && int(s.threads) >= m.limit {
		s.refuses = true
		return false
	}
	s.threads++
	w := &s.workers[i]
	*w = modelWorker{at: ownQueue, searches: true, away: w.away, thread: true, held: w.held}
	return true
}

// holdsUp reports whether worker k runs a goroutine that does not give its turn away.
func (m *sleepModel) holdsUp(s *modelState, k int) bool {
	w := &s.workers[k]
	if w.at != running {
		return false
	}
	g := w.runs - 1
	text := m.program[g]
	return int(s.step[g]) < len(text) && (text[s.step[g]] == 'f' || text[s.step[g]] == 'h')
}

// after returns the states that one step of worker k can lead to.
func (m *sleepModel) after(s modelState, k int) []modelState {
	w := &s.workers[k]
	own := &s.queue[k]
	engage := func(back uint8, must bool) { w.at, w.back, w.must, w.tries = wake1, back, must, false }
	look := func(from uint8) { w.at, w.from = look1, from }
	engaged := func() { // sought returns true
		if w.at = w.back; w.tries {
			w.at = trying3
		}
	}
	found := func() { // nextOf has returned
		switch {
		case w.leaves:
			w.at = settling
		case w.next == 0:
			w.at = mayStart
		case w.searches:
			w.at = calming
		default:
			w.at = settled
		}
	}
	take := func() {
		n := min(s.all.size()/2+1, s.all.size()) // s.shares is 1 or 2: the larger share is walked
		w.next = s.all.pop()
		for ; n > 1; n-- {
			if s.pin[s.all[0]-1] != 0 && m.mistake != "a pinned one comes with another from the queue of all" {
				break // it stays where whoever has a place for it looks
			}
			w.more.push(s.all.pop())
		}
		if w.more.size() > 0 {
			w.at = sharing
		} else {
			found()
		}
	}
	others := []modelState{}
	fromAnother := func() { // fromOthers for one goroutine: the oldest one of any other worker
		for i := range int(s.slots) {
			if i == k || s.queue[i].size() == 0 {
				continue
			}
			t := s
			w = &s.workers[k]
			w.next = s.queue[i].pop()
			found()
			others = append(others, s)
			s = t
			w = &s.workers[k]
		}
	}
	switch w.at {
	case noThread, parted, watched:
		return nil
	case running:
		g := w.runs - 1
		text := m.program[g]
		if p := s.pin[g]; p != 0 && int(p-1) != k {
			s.fault = 1
		} else if w.mine != 0 && w.mine != w.runs {
			s.fault = 2
		}
		if int(s.step[g]) == len(text) {
			w.runs, w.leaves, w.at = 0, true, ownQueue
			if w.mine != 0 {
				s.pin[g], w.mine, w.ends, w.at = 0, 0, true, settling
			}
			break
		}
		op := text[s.step[g]]
		if op == 'f' {
			return nil
		}
		if s.locked && (op == 'p' || op >= 'A' && op < 'P') {
			return nil
		}
		s.step[g]++
		if op >= 'A' && op < 'P' {
			if to := op - 'A'; s.parked[to] {
				s.parked[to] = false
				w.next, w.at = to+1, putting
				if s.pin[to] != 0 {
					w.at = ready1
				}
			} else {
				s.signals[to]++
			}
			break
		}
		switch op {
		case 'h':
		case 'c', 'x':
			w.at = marking
		case 'P':
			s.pin[g], w.mine = uint8(k+1), w.runs
		case 'U':
			s.pin[g], w.mine = 0, 0
		case 'p':
			if s.signals[g] > 0 {
				s.signals[g]--
				break
			}
			s.locked = true // until it has left its stack
			w.before, w.runs, w.parks, w.leaves, w.at = w.runs, 0, true, true, ownQueue
			if w.mine != 0 {
				w.at = settling // nothing is drawn: this worker runs no other goroutine
			}
		case 'y':
			waits := s.all.size()
			for i := range int(s.slots) {
				waits += s.queue[i].size()
			}
			// One that is asked since more run than are to leaves also where nobody waits.
			if waits > 0 || m.tooMany(&s) {
				w.before, w.runs, w.leaves, w.at = w.runs, 0, true, ownQueue
				if w.mine != 0 {
					w.at = settling
				}
			}
		default:
			w.next, w.at = op-'0'+1, putting
		}
	case putting:
		if own.size() == modelRing {
			for range modelRing / 2 {
				s.all.push(own.pop())
			}
			break
		}
		own.push(w.next)
		w.next = 0
		engage(running, false)

	// One that is pinned and is made ready goes on at once where a place is free.
	case ready1:
		w.count, w.asleep, w.at = s.count, s.asleep, ready2
	case ready2:
		w.at = ready3
		if w.count >= m.wanted(&s) {
			w.count, w.asleep, w.at = 0, 0, lining
			if m.mistake == "a pinned one waits in the queue of a worker" {
				w.at = putting
			}
		}
	case ready3:
		same := w.count == s.count && w.asleep == s.asleep
		if w.count, w.asleep, w.at = 0, 0, ready1; same {
			s.changes()
			s.count++
			w.at = ready4
		}
	case ready4:
		m.handOver(&s, w.next)
		w.next, w.at = 0, running

	case lining:
		s.all.push(w.next)
		w.next = 0
		engage(running, false)

	// A function of C that may wait keeps the worker, and another one takes its place.
	case marking:
		s.marks, w.at = true, marked
	case marked:
		if w.inC = mayWait; m.mistake == "the mark comes after the look" {
			w.inC = 0
		}
		look(marked)
		if m.mistake == "who waits in C does not look at the queues" {
			w.from, w.at = 0, inside
		}
	case inside:
		if g := w.runs - 1; m.program[g][s.step[g]-1] == 'c' {
			if s.signals[g] == 0 {
				return nil
			}
			s.signals[g]--
		}
		w.at = back1
	case back1:
		if w.at = running; w.inC == isCounted {
			w.at = back2
		}
		w.inC = 0
	case back2:
		s.holds--
		w.at = running

	case ownQueue:
		if !w.leaves && m.tooMany(&s) {
			other := s
			other.workers[k].at = empties1
			if m.mistake == "a worker that retires gives its goroutines away once it is gone" {
				other.workers[k].at = retire1
			}
			others = append(others, other)
		}
		if w.leaves && m.tooMany(&s) { // each 61st turn asks this, and leaves its queue as it is
			other := s
			w = &other.workers[k]
			found()
			others = append(others, other)
			w = &s.workers[k]
		}
		fromAnother()                           // each 61st turn begins with the others
		if own.size() > 0 && s.all.size() > 0 { // each 61st turn begins with the queue of all
			other := s
			w = &other.workers[k]
			t := s
			s = other
			w = &s.workers[k]
			take()
			others = append(others, s)
			s = t
			w = &s.workers[k]
		}
		if own.size() > 1 { // take gives the newest where many wait
			other := s
			w, own = &other.workers[k], &other.queue[k]
			w.next = own.popLast()
			found()
			others = append(others, other)
			w, own = &s.workers[k], &s.queue[k]
		}
		if own.size() > 0 {
			w.next = own.pop()
			found()
		} else {
			w.at = shared
		}
	case shared:
		if s.all.size() > 0 {
			take()
			break
		}
		if w.leaves && w.before != 0 && !w.parks { // leave: a goroutine that gave its turn away
			fromAnother()
		}
		found()
	case sharing:
		if own.size() == modelRing {
			for range modelRing / 2 {
				s.all.push(own.pop())
			}
			break
		}
		own.push(w.more.pop())
		if w.more.size() == 0 {
			found()
			if m.mistake != "what comes with another from the queue of all wakes nobody" {
				engage(w.at, false)
			}
		}
	case settling:
		w.leaves, w.at = false, settled
		if w.parks {
			s.parked[w.before-1], s.locked = true, false
			w.before, w.parks = 0, false
		} else if w.before != 0 {
			s.all.push(w.before)
			w.before = 0
			if m.mistake != "a goroutine that gave its turn away wakes nobody" {
				engage(settled, false)
			}
		}
	case settled:
		switch {
		case w.mine != 0 || w.ends || w.next != 0 && s.pin[w.next-1] != 0:
			w.at = empties1
		case w.next == 0:
			w.at = ownQueue // find, by a worker that does not search
		default:
			w.runs, w.next, w.at = w.next, 0, running
		}

	// What waits in the queue of a worker goes to that of all, before the worker retires, its goroutine is
	// left pinned to it, or it hands its place to another one.
	case empties1:
		if w.at = empties2; own.size() > 0 {
			w.given = own.pop()
			break
		}
		switch {
		case w.mine != 0 || w.ends:
			w.at = apart1
		case w.next != 0:
			w.at = hands1
		case m.mistake == "a worker that retires gives its goroutines away once it is gone":
			w.at = retire4
		default:
			w.at = retire1
		}
	case empties2:
		s.all.push(w.given)
		w.given, w.at = 0, empties1

	// A pinned goroutine has left. Its worker runs no other one, so it gives its place away.
	case apart1:
		w.away, w.at = isKept, apart2
		if w.ends {
			w.away = isGoing
		}
	case apart2:
		s.becomes(w, -1, 0)
		look(apart2)
		if m.mistake == "a pinned one leaves its place without a look at the queues" {
			w.last, w.stale, w.from = false, false, 0
			w.at = m.leaving(w, k)
		}
	case keeps:
		if !w.woken {
			return nil
		}
		w.woken, w.away = false, isAwake
		w.runs, w.at = w.mine, running
	case parts:
		s.threads--
		*w = modelWorker{away: isGone, held: w.held}

	// What was drawn is pinned to another worker: this one gives its place to that one.
	case hands1:
		w.away, w.at = isRetired, hands2
	case hands2:
		m.handOver(&s, w.next)
		w.next = 0
		look(hands2)

	case mayStart:
		if !w.searches {
			other := s
			other.workers[k].at = slept1
			others = append(others, other)
			w.searches = true
			s.searching++
		}
		w.at = searching
	case searching:
		// It may find nothing where there is something, since it looks at one after the other.
		for i := range int(s.slots) {
			n := s.queue[i].size()
			if i == k || n == 0 {
				continue
			}
			other := s
			o := &other.workers[k]
			for n -= n / 2; n > 1; n-- {
				o.more.push(other.queue[i].pop())
			}
			o.next, o.at = other.queue[i].pop(), calming
			if o.more.size() > 0 {
				o.at = stolen
			}
			others = append(others, other)
		}
		w.at = slept1
	case stolen:
		for w.more.size() > 0 {
			own.push(w.more.pop())
		}
		w.at = calming
	case calming:
		s.searching--
		w.searches, w.at = false, settled
		if s.searching == 0 && m.mistake != "who found something wakes nobody" {
			engage(settled, false)
		}
	case slept1:
		w.away, w.at = sleeps, slept2
	case slept2:
		s.becomes(w, 0, 1)
		if w.searches {
			w.at = slept3
		} else {
			look(slept3)
		}
	case slept3:
		s.searching--
		look(slept3)
	case slept4:
		if w.back = sleeping; w.away == sleeps {
			w.away, w.last, w.stale, w.at = isAwake, false, false, slept5
			break
		}
		look(slept4) // another worker wakes it, and lastAwake looks at the queues itself
	case slept5:
		s.changes()
		s.asleep--
		w.at = slept6
	case slept6:
		s.searching++
		w.searches, w.at = true, ownQueue
	case sleeping:
		if !w.woken {
			return nil
		}
		if w.away == isGoing {
			w.woken, w.at = false, parts
			break
		}
		w.woken, w.searches, w.at = false, true, ownQueue

	case wake1:
		w.at = wake2
		if s.searching != 0 {
			engaged()
		}
	case wake2:
		w.count, w.at = s.count, wake4
		if s.asleep == 0 {
			w.at = wake3
		}
	case wake3:
		w.at = wake4
		if m.mistake == "a free place is filled by nobody" {
			engaged()
		} else if w.count >= m.wanted(&s) {
			if w.from, w.at = wake3, count1; !s.marks || m.mistake == "who finds no place does not look for one that waits in C" {
				w.from = 0
				engaged()
			}
		} else if !w.must && s.refuses {
			w.from, w.at = wake3, bound
		}
	case wake4:
		if s.searching != 0 {
			engaged()
			break
		}
		s.searching = 1
		w.i, w.at = 0, wake5
	case wake5:
		switch {
		case int8(w.i) >= s.slots:
			w.i, w.at = 0, fill1
			if !w.must && s.refuses {
				w.at = enough
			}
		case s.workers[w.i].away == sleeps:
			s.workers[w.i].away = isAwake
			w.at = wake6
		default:
			w.i++
		}
	case wake6:
		s.changes()
		s.asleep--
		w.at = wake7
	case wake7:
		if o := &s.workers[w.i]; o.thread {
			o.woken = true
		} else if !m.starts(&s, w.i) {
			w.at = wake8
			break
		}
		w.i = 0
		engaged() // it counts as one that searches from here on
	case wake8:
		s.workers[w.i].away = isGone
		w.at = wake9
	case wake9:
		s.changes()
		s.count--
		w.i++
		w.at = wake5

	case count1:
		switch {
		case int8(w.i) >= s.slots:
			m.counts(&s, w, false)
		case s.workers[w.i].inC == mayWait:
			w.at = count2
		default:
			w.i++
		}
	case count2:
		s.holds++
		w.at = count3
	case count3:
		if s.workers[w.i].inC != mayWait {
			w.at = count4
			break
		}
		s.workers[w.i].inC = isCounted
		m.counts(&s, w, true)
	case count4:
		s.holds--
		w.i++
		w.at = count1

	case fill1:
		w.count, w.asleep, w.at = s.count, s.asleep, fill2
	case fill2:
		w.at = fill3
		if w.count >= m.wanted(&s) {
			w.at = enough
		}
	case fill3:
		if w.count != s.count || w.asleep != s.asleep {
			w.at = fill1
			break
		}
		s.changes()
		s.count++
		w.at = nearest
	case nearest:
		if s.all.size() > 0 && s.pin[s.all[0]-1] != 0 {
			w.given, w.at = s.all.pop(), pinned2
			break
		}
		w.i, w.found, w.threads, w.most, w.at = 0, 0, 0, m.room(), fill4
	case fill4:
		if int8(w.i) >= s.slots {
			at := w.found
			if w.threads >= w.most {
				w.i, w.found, w.threads, w.most, w.at = 0, 0, 0, 0, pinned1
				break
			}
			if at == 0 {
				s.workers[s.slots].away = isGone
				s.slots++
				at = uint8(s.slots)
			}
			w.i, w.found, w.threads, w.most, w.at = at-1, 0, 0, 0, fill5
			break
		}
		o := &s.workers[w.i]
		if o.away == isGone {
			w.found = w.i + 1
			w.i++
			break
		}
		if o.away == isRetired {
			w.found, w.threads, w.most, w.at = 0, 0, 0, fill5
			break
		}
		if o.away == isGoing && m.mistake != "a thread that ends counts until it is gone" {
			w.most = min(w.most+1, m.room()+modelAtEnd)
		}
		w.threads++
		w.i++
	case fill5:
		s.workers[w.i].away = isAwake
		w.at = fill6
	case fill6:
		if o := &s.workers[w.i]; o.thread {
			o.woken = true
		} else if !m.starts(&s, w.i) {
			w.at = fill7
			break
		}
		w.i = 0
		engaged()
	case fill7:
		s.workers[w.i].away = isGone
		w.i, w.at = 0, pinned1

	case pinned1:
		w.at = none1
		for i := range s.all.size() {
			if s.pin[s.all[i]-1] != 0 && m.mistake != "a pinned one in the queue waits for a thread of another" {
				w.given, w.at = s.all.take(i), pinned2
				break
			}
		}
	case pinned2:
		s.searching--
		w.at = pinned3
	case pinned3:
		m.handOver(&s, w.given)
		w.given, w.at = 0, none3
		if m.mistake == "who gives a place to a pinned one does not look again" {
			engaged()
		}

	case none1:
		s.becomes(w, -1, 0)
		w.at = none2
	case none2:
		s.searching--
		if w.at = none3; m.mistake == "who finds no thread looks who is awake before others may search" {
			w.at = none4
		}
	case none3:
		w.notes(&s)
		w.at = none4
	case none4:
		if !w.last && m.mistake == "who finds no thread leaves what waits to those who are awake" {
			w.stale = false
			engaged()
			break
		}
		look(none4)
	case none5:
		w.from, w.at = none5, bound
		if m.mistake == "who finds no thread does not look for one that rests" {
			w.i, w.at = uint8(s.slots), rests
		} else if w.count >= m.wanted(&s) {
			if w.at = count1; !s.marks || m.mistake == "who finds no thread does not look for one that waits in C" {
				w.i, w.at = uint8(s.slots), rests
			}
		}
	case bound:
		w.threads, w.most, w.at = 0, m.room(), rests
		if m.mistake == "who finds no thread does not look for a pinned one" || m.mistake == "a pinned one in the queue waits for a thread of another" {
			break
		}
		for i := range s.all.size() {
			if s.pin[s.all[i]-1] != 0 {
				w.found = 1
			}
		}
	case rests:
		if w.found == 0 && int8(w.i) < s.slots && s.workers[w.i].away != isRetired {
			switch s.workers[w.i].away {
			case isGone:
			case isGoing:
				if m.mistake != "a thread that ends counts until it is gone" {
					w.most = min(w.most+1, m.room()+modelAtEnd)
				}
				w.threads++
			default:
				w.threads++
			}
			w.i++
			break
		}
		// There may be room for a thread, since one has begun to end after this one has looked for a worker.
		found, from := int8(w.i) < s.slots || w.threads < w.most && !s.refuses && m.mistake != "who finds no thread does not see that one ends", w.from
		w.found, w.threads, w.most = 0, 0, 0
		w.i, w.from = 0, 0
		switch {
		case found && from == wake3:
			w.must, w.at = true, wake4
		case found:
			w.last, w.stale, w.must, w.at = false, false, true, wake1
		case from == wake3 || w.count != 0:
			w.last, w.stale = false, false
			engaged() // somebody is awake, nobody sleeps, and there is no thread
		default:
			w.last, w.stale, w.at = false, false, trying1
			if w.tries {
				w.at = trying2
			}
		}
	case enough:
		s.searching--
		if m.mistake == "who woke nobody does not look again" {
			engaged()
		} else {
			look(enough)
		}

	case trying1:
		if s.trying {
			w.at = w.back
			break
		}
		s.trying, w.tries, w.must, w.at = true, true, true, wake1
	case trying2:
		if !m.hope(&s) {
			return nil // the program ends for want of a thread
		}
		w.at = wake1
	case trying3:
		s.trying, w.tries = false, false
		w.at = trying4
		if m.mistake == "who has tried for all does not look again" {
			w.at = w.back
		}
	case trying4:
		if w.at = w.back; s.count == s.asleep {
			look(trying4)
		}

	case retire1:
		w.count, w.asleep, w.at = s.count, s.asleep, retires
	case retires:
		w.at = retire2
		if w.count <= m.wanted(&s) {
			w.at = ownQueue
		}
	case retire2:
		if w.count != s.count || w.asleep != s.asleep {
			w.at = retire1
			break
		}
		s.becomes(w, -1, 0)
		w.at = retire3
	case retire3:
		w.away, w.at = isRetired, retire4
		if m.mistake == "a worker that retires gives its goroutines away once it is gone" {
			w.at = empties1
		}
	case retire4:
		if w.searches {
			w.searches = false
			s.searching--
		}
		look(retire4)

	case verify:
		reports := w.last && (!w.stale || m.mistake == "the count is not read again before the report")
		w.last, w.stale = false, false
		if !reports {
			if w.at = w.back; w.tries {
				w.at = trying3
			}
			break
		}
		w.at = watched
		if s.reported {
			// The first one ends the program in its own time, and this one does nothing any more.
			s.twice = m.mistake == "a second worker reports as well"
			break
		}
		waits, held := m.left(&s)
		s.reported, s.early = true, waits+held > 0

	// The monitor, which looks again and again for workers that are held up. A look that finds
	// nothing to do is no step.
	case minding:
		waits, _ := m.left(&s)
		// A thread that had nothing to do for long ends, and the last workers without one are forgotten.
		for i := m.places; i < int(s.slots) && !s.refuses; i++ {
			if s.workers[i].away == isRetired && (s.searching == 0 || m.mistake == "a thread is told to end while another worker gives it a place") {
				other := s
				other.searching++
				other.workers[k].i, other.workers[k].at = uint8(i), dismiss1
				others = append(others, other)
			}
		}
		if last := int(s.slots) - 1; last >= m.places && !s.refuses && s.workers[last].away == isGone && !s.workers[last].held && (s.searching == 0 || m.mistake == "a worker is forgotten while another one gives it a thread") {
			other := s
			other.searching++
			other.workers[k].at = shorten1
			others = append(others, other)
		}
		for i := range int(s.slots) {
			o := &s.workers[i]
			holds := m.holdsUp(&s, i)
			if o.held && !holds {
				other := s
				other.workers[i].held = false
				other.holds--
				others = append(others, other)
			}
			if holds && !o.held && s.asleep == 0 && waits > 0 {
				other := s
				other.workers[i].held = true
				other.holds++
				other.workers[k].at, other.workers[k].from = look1, mind1
				others = append(others, other)
			}
		}
		if s.count < m.wanted(&s) && s.asleep == 0 && waits > 0 && s.searching == 0 && m.hope(&s) && m.mistake != "one more stands in only when a worker is found held up" {
			other := s
			other.workers[k].at, other.workers[k].from = look1, mind1
			others = append(others, other)
		}
		if s.count >= m.wanted(&s) && s.asleep == 0 && waits > 0 && m.uncounted(&s) > 0 {
			other := s
			other.workers[k].at, other.workers[k].from = count1, mind1
			others = append(others, other)
		}
		return others
	case dismiss1:
		s.workers[w.i].away, w.at = isGoing, dismiss2
	case dismiss2:
		s.workers[w.i].woken = true
		w.i, w.at = 0, mind2
	case shorten1:
		s.slots--
		w.at = mind2
	case mind2:
		s.searching--
		look(mind2)

	case look1:
		w.i, w.at = 0, look2
		if s.all.size() > 0 {
			m.looked(w, k, true)
		}
	case look2:
		switch {
		case int8(w.i) >= s.slots:
			m.looked(w, k, false)
		case s.queue[w.i].size() > 0:
			m.looked(w, k, true)
		default:
			w.i++
		}
	}
	return append(others, s)
}

// counts goes on where countsOne was called.
func (m *sleepModel) counts(s *modelState, w *modelWorker, found bool) {
	from := w.from
	w.i, w.from = 0, 0
	switch from {
	case wake3: // sought
		switch {
		case !found:
			if w.at = w.back; w.tries {
				w.at = trying3
			}
		case !w.must && s.refuses:
			w.from, w.at = wake3, bound
		default:
			w.at = wake4
		}
	case none5: // sought
		if w.from, w.at = none5, bound; !found {
			w.i, w.at = uint8(s.slots), rests
		}
	case mind1: // watch
		if w.at = minding; found {
			w.last, w.stale = false, false
			w.at, w.back, w.must, w.tries = wake1, minding, true, false
		}
	}
}

// uncounted returns how many workers have a goroutine in C that nobody has counted yet.
func (m *sleepModel) uncounted(s *modelState) int8 {
	n := int8(0)
	for i := range int(s.slots) {
		if s.workers[i].inC == mayWait {
			n++
		}
	}
	return n
}

// handOver has the worker go on that a goroutine is pinned to, which has a place from here on.
func (m *sleepModel) handOver(s *modelState, g uint8) {
	o := &s.workers[s.pin[g-1]-1]
	if o.woken || o.mine != g {
		s.fault = 4
	}
	o.away, o.woken = isAwake, true
}

// leaving returns where a worker stands once it has given its place away, whose goroutine is pinned to it.
func (m *sleepModel) leaving(w *modelWorker, k int) uint8 {
	switch {
	case !w.ends:
		return keeps
	case k == 0:
		return parted
	}
	return parts
}

// looked goes on where anyWaits was called.
func (m *sleepModel) looked(w *modelWorker, k int, waits bool) {
	from := w.from
	w.i, w.from = 0, 0
	sought := w.back
	if w.tries {
		sought = trying3
	}
	engage := func(back uint8, must bool) {
		w.last, w.stale = false, false
		w.at, w.back, w.must, w.tries = wake1, back, must, false
	}
	switch from {
	case marked: // waitsInC
		if w.at = inside; m.mistake == "the mark comes after the look" {
			w.inC = mayWait
		}
		if waits {
			engage(inside, false)
		}
	case slept3: // find
		w.at, w.back = verify, sleeping
		if waits && m.mistake != "a worker sleeps without a second look" {
			w.at = slept4
		}
	case slept4: // lastAwake
		if w.at, w.back = verify, sleeping; waits {
			w.last, w.stale, w.at = false, false, sleeping
		}
	case enough: // sought
		if w.at = sought; waits {
			w.at = wake1
		}
	case none4: // sought
		switch {
		case !waits:
			w.at = verify
		case w.asleep == 0:
			w.at = none5
		default:
			w.last, w.stale, w.must, w.at = false, false, true, wake1
		}
	case trying4: // engage
		if w.at = w.back; waits {
			w.at = trying1
		}
	case retire4: // retires
		if waits {
			engage(sleeping, false)
			break
		}
		w.at, w.back = verify, sleeping
		if m.mistake == "a worker that retires does not see that it was the last" {
			w.last, w.stale, w.at = false, false, sleeping
		}
	case apart2: // apart
		if waits {
			engage(m.leaving(w, k), true)
			break
		}
		w.at, w.back = verify, m.leaving(w, k)
	case hands2: // hands
		if w.at = sleeping; waits && m.mistake != "who hands on its place leaves its thread idle" {
			engage(sleeping, false)
		}
	case mind2: // dismisses, shortens
		if w.at = minding; waits && m.mistake != "who ends a thread does not look again" {
			engage(minding, true)
		}
	case mind1: // watch
		if w.at = minding; waits {
			engage(minding, true)
		}
	}
}

// hope reports whether a goroutine that waits in a queue, while nobody comes to it, can have a thread: one that
// has nothing to do, its own, or a new one.
func (m *sleepModel) hope(s *modelState) bool {
	waits, _ := m.left(s)
	threads := int8(0)
	for i := range int(s.slots) {
		w := &s.workers[i]
		if (w.away == isRetired || w.away == sleeps) && w.at == sleeping {
			return true
		}
		if w.thread && !w.ends && w.away != isGoing {
			threads++
		}
	}
	pinned := func(waiting row) bool {
		for i := range waiting.size() {
			if s.pin[waiting[i]-1] != 0 {
				return true
			}
		}
		return false
	}
	if pinned(s.all) {
		return true
	}
	for i := range int(s.slots) {
		if pinned(s.queue[i]) {
			return true
		}
	}
	return waits == 0 || threads < m.room() && (m.limit == 0 || int(s.threads) < m.limit)
}

// left counts the goroutines that wait in a queue, and the workers that have one that can run.
func (m *sleepModel) left(s *modelState) (int, int) {
	waits, held := s.all.size(), 0
	for i := range int(s.slots) {
		w := &s.workers[i]
		waits += s.queue[i].size()
		if w.runs != 0 || w.next != 0 || w.given != 0 || w.mine != 0 && w.woken || w.before != 0 && !w.parks || w.more.size() > 0 {
			held++
		}
	}
	return waits, held
}

// wrong says what is wrong with a state in which nothing moves any more.
func (m *sleepModel) wrong(s modelState) string {
	waits, _ := m.left(&s)
	asleep, stopped, trying, rests := 0, 0, false, false
	for i := range int(s.slots) {
		w := &s.workers[i]
		rests = rests || w.away == isRetired
		if w.away == sleeps {
			asleep++
		}
		if w.at == sleeping || w.at == noThread || w.at == keeps || w.at == parted {
			stopped++
		}
	}
	// Also the monitor tries for all, where it finds goroutines that wait and has no thread for them.
	for k := range m.workers(&s) {
		trying = trying || s.workers[k].at == trying2
	}
	switch {
	case s.reported, trying && waits > 0:
		return ""
	case trying:
		return "the program ends for want of a thread, and no goroutine waits for one"
	case stopped == int(s.slots):
		return "every goroutine waits, and nobody says so"
	case waits > 0 && asleep > 0:
		return "a goroutine waits in a queue while a worker sleeps"
	case waits > 0 && s.count < m.wanted(&s)+m.uncounted(&s) && (rests || m.hope(&s) && (m.minds || !s.refuses)):
		return "a goroutine waits in a queue, and a place is free"
	case asleep != int(s.asleep):
		return "the number of the workers that sleep is wrong"
	case s.searching != 0:
		return "a worker counts as one that searches, and none does"
	case s.trying:
		return "a worker counts as one that tries for all, and none does"
	}
	return ""
}

// atAll says what is wrong with a state whatever follows it.
func (m *sleepModel) atAll(s *modelState) string {
	switch s.fault {
	case 1:
		return "a pinned goroutine runs on another thread"
	case 2:
		return "another goroutine runs on the thread of a pinned one"
	case 4:
		return "a worker is given a goroutine that it does not wait for"
	}
	n, threads := 0, int8(0)
	for i := range int(s.slots) {
		if s.workers[i].at == running {
			n++
		}
		if w := &s.workers[i]; w.thread && !w.ends && w.away != isGoing {
			threads++
		}
	}
	switch {
	case s.early:
		return "a goroutine can run, and the program ends since all wait"
	case s.twice:
		return "two workers report at once that every goroutine waits"
	case !m.minds && !s.marks && n > m.places:
		return "more goroutines run than are to"
	case threads > m.room():
		return "there are more threads than there may be"
	}
	return ""
}

// The first state: the program begins `main`, and the others wait for their threads or look for work.
func (m *sleepModel) first() modelState {
	first := modelState{slots: int8(m.places), count: int8(m.places), threads: 1}
	for i := 1; i < m.places; i++ {
		if w := &first.workers[i]; m.awake {
			w.at, w.searches, w.thread = ownQueue, true, true
			first.searching++
			first.threads++
		} else {
			w.away = sleeps
			first.asleep++
		}
	}
	first.workers[0].at, first.workers[0].runs, first.workers[0].thread = running, 1, true
	if monitor := &first.workers[m.monitor()]; m.minds {
		if monitor.at = minding; m.helps {
			first.workers[0].held, first.holds = true, 1
			monitor.at, monitor.back, monitor.must = wake1, minding, true
		}
	}
	return first
}

// A mark is what is kept of a state that was seen: a sum of all its bytes.
type mark [16]byte

func (s *modelState) mark() mark {
	sum := sha256.Sum256(unsafe.Slice((*byte)(unsafe.Pointer(s)), unsafe.Sizeof(*s)))
	return mark(sum[:16])
}

// walk goes through every state that can be reached, and returns how many there are and what is
// wrong with one of them. It gives up after most of them, where that is not 0.
func (m *sleepModel) walk(most int) (int, string) {
	if m.monitor() >= modelSlots {
		return 0, "the model has too few workers for this"
	}
	first := m.first()
	seen := map[mark]struct{}{first.mark(): {}}
	for todo := []modelState{first}; len(todo) > 0; {
		if most != 0 && len(seen) > most {
			return len(seen), tooManyStates
		}
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if what := m.atAll(&s); what != "" {
			return len(seen), what
		}
		moved, again, vain := false, false, true
		for k := range m.workers(&s) {
			next := m.after(s, k)
			if len(next) > 0 && s.workers[k].asksAgain() {
				again = true
			} else if len(next) > 0 {
				moved = true
			}
			for _, n := range next {
				n.workers[k].forgets()
				at := n.mark()
				if _, ok := seen[at]; !ok {
					seen[at] = struct{}{}
					todo = append(todo, n)
				}
			}
		}
		if moved || s.reported {
			continue
		}
		if again {
			for k := range m.workers(&s) {
				vain = vain && (!s.workers[k].asksAgain() || m.inVain(s, k))
			}
			if vain {
				return len(seen), "there is a thread for a goroutine, and whoever looks for one does not find it"
			}
			continue
		}
		if what := m.wrong(s); what != "" {
			return len(seen), what
		}
	}
	return len(seen), ""
}

// workers returns how many workers there are to look at, with the monitor.
func (m *sleepModel) workers(s *modelState) int {
	if m.minds {
		return m.monitor() + 1
	}
	return int(s.slots)
}

// asksAgain reports whether a worker looks again and again for something that others change.
func (w *modelWorker) asksAgain() bool { return w.at == trying2 || w.at == minding }

// forgets takes away what a worker has read and does not use any more, so that fewer states differ.
func (w *modelWorker) forgets() {
	if w.at < wake1 && w.at != ready2 && w.at != ready3 {
		w.back, w.must, w.count, w.asleep = 0, false, 0, 0
	}
}

// inVain reports whether a worker that tries again comes back to the same state, where no other one does anything.
func (m *sleepModel) inVain(s modelState, k int) bool {
	at := s
	for range 200 {
		for i := range m.workers(&at) {
			if i != k && !at.workers[i].asksAgain() && len(m.after(at, i)) > 0 {
				return false
			}
		}
		next := m.after(at, k)
		if len(next) == 0 {
			return false
		}
		at = next[len(next)-1]
		if at.workers[k].forgets(); at.workers[k].at == s.workers[k].at {
			return at.count == s.count && at.asleep == s.asleep && at.threads == s.threads && at.all == s.all && at.queue == s.queue && at.holds == s.holds && at.slots == s.slots
		}
	}
	return true
}

func (m *sleepModel) String() string {
	text := strings.Join(m.program, "|") + " with " + strconv.Itoa(m.places) + " places and " + strconv.Itoa(m.more) + " more threads"
	if m.awake {
		text += ", all awake"
	}
	if m.limit != 0 {
		text += ", of which the system gives " + strconv.Itoa(m.limit)
	}
	if m.minds {
		text += ", with the monitor"
	}
	if m.helps {
		text += ", which has just found one held up"
	}
	return text
}

// The programs of the model. Goroutine 0 is the one that runs `main`.
var sleepPrograms = []string{
	"1yf|f",
	"12yf|yf|yf",
	"12yf|y|f",
	"12f|yf|yf",
	"123f|||",
}

// waitPrograms are those in which goroutines wait for each other, and where all do in the end.
var waitPrograms = []string{
	"p",
	"1pp|A",
	"1pBp|ApA",
	"12ppp|A|A",
	"12pp|yA|p",
	"12yp|Cp|p",
	"1pp|2yA|A",
}

// heldPrograms are those in which goroutines hold their worker up while others wait.
var heldPrograms = []string{
	"1h2f||",
	"1h2hf|h|",
	"12hf|hy|h",
	"1hpf|hA",
}

// pinnedPrograms are those in which goroutines are pinned to their threads.
var pinnedPrograms = []string{
	"P",
	"1P|f",
	"1Pp|A",
	"1PpUy|Ay",
	"1PpBpB|PApAp",
	"1PyypU|yAy",
	"12PpB|PpA|A",
	"12p|PpA|PB",
	"12y|Py|Py",
	"12Pp|Pp|Pyp",
	"1Pp|PA",
	"12Pp|Py|PA",
	"1Php|hA",
	"12f|Pyf|f",
	"1pBf|PAp",
	"12pBf|PAp|y",
	"12pBy|PAp|yf",
	"12Bf|Pp|f",
}

// blockingPrograms are those that call functions of C which may wait.
var blockingPrograms = []string{
	"1c|A",
	"1xf|f",
	"1cc|AyA",
	"12c|cA|B",
	"12cf|A|f",
	"12xp|cA|B",
	"1cpB|xAAp",
	"1Pc|PyA",
	"1xPxy|yxf",
	"12Pcp|PA|xA",
	"12x|x|x",
	"12yc|yA|yf",
}

// walkedAtMost returns how many states are looked at in one walk. The longer ones have millions, and are walked
// further where the tests are run for longer, as in `just stress`.
func walkedAtMost() int {
	if os.Getenv("CB_STRESS") != "" {
		return 5000000
	}
	return 100000
}

const tooManyStates = "too many states"

// walkEach walks each of the programs on each of the machines, which have none, and wants least of the walks to come to
// their end.
func walkEach(t *testing.T, programs []string, machines []sleepModel, least int32) {
	t.Helper()
	t.Parallel()
	var states, whole atomic.Int64
	t.Run("walks", func(t *testing.T) {
		for _, program := range programs {
			for _, m := range machines {
				m.program = strings.Split(program, "|")
				t.Run(m.String(), func(t *testing.T) {
					t.Parallel()
					n, wrong := m.walk(walkedAtMost())
					states.Add(int64(n))
					switch wrong {
					case "":
						whole.Add(1)
					case tooManyStates:
					default:
						t.Errorf("after %d states: %s", n, wrong)
					}
				})
			}
		}
	})
	t.Logf("%d of %d walks came to their end, and had %d states with the others", whole.Load(), len(programs)*len(machines), states.Load())
	if whole.Load() < int64(least) {
		t.Errorf("%d walks came to their end, and %d did before", whole.Load(), least)
	}
}

func TestNoGoroutineIsLeftWhileAWorkerSleeps(t *testing.T) {
	walkEach(t, sleepPrograms, []sleepModel{
		{places: 1, more: 1},
		{places: 2},
		{places: 2, more: 1, awake: true},
		{places: 2, more: 1, limit: 1},
		{places: 3},
		{places: 3, awake: true},
		{places: 3, limit: 2},
		{places: 3, limit: 3, minds: true, awake: true},
	}, 27)
}

// TestOneMoreStandsInWhereOneIsHeldUp walks the model with goroutines that do not give their turn
// away, for a while or for ever.
func TestOneMoreStandsInWhereOneIsHeldUp(t *testing.T) {
	walkEach(t, heldPrograms, []sleepModel{
		{places: 1, more: 1, minds: true},
		{places: 1, more: 2, minds: true},
		{places: 1, more: 2, limit: 1, minds: true},
		{places: 2, more: 1, minds: true},
		{places: 2, more: 1, limit: 2, minds: true, awake: true},
	}, 8)
}

// TestTheProgramEndsWhereAllWait walks the model with goroutines that wait for each other.
func TestTheProgramEndsWhereAllWait(t *testing.T) {
	walkEach(t, waitPrograms, []sleepModel{
		{places: 1},
		{places: 2},
		{places: 2, awake: true},
		{places: 3, limit: 2},
		{places: 1, more: 1, minds: true, helps: true},
		{places: 1, more: 1, limit: 1, minds: true, helps: true},
	}, 35)
}

// TestAPinnedGoroutineHasItsThread walks the model with goroutines that are pinned.
func TestAPinnedGoroutineHasItsThread(t *testing.T) {
	walkEach(t, pinnedPrograms, []sleepModel{
		{places: 1},
		{places: 1, more: 1},
		{places: 1, more: 2, awake: true},
		{places: 1, more: 2, limit: 2},
		{places: 1, more: 1, limit: 1, minds: true},
		{places: 1, more: 1, minds: true, helps: true},
		{places: 2, awake: true},
		{places: 2, more: 1},
		{places: 2, more: 1, limit: 1},
		{places: 3, awake: true},
	}, 95)
}

// TestAnotherOneGoesOnWhileCWaits walks the model with goroutines in functions of C that may wait. There is a monitor in
// some of the walks only: the place is found without it.
func TestAnotherOneGoesOnWhileCWaits(t *testing.T) {
	walkEach(t, blockingPrograms, []sleepModel{
		{places: 1, more: 1},
		{places: 1, more: 2, awake: true},
		{places: 1, more: 2, limit: 2},
		{places: 1, more: 1, minds: true},
		{places: 2, awake: true},
		{places: 2, more: 1},
		{places: 2, more: 1, limit: 2, awake: true},
	}, 48)
}

// TestTheModelWithDrawnPrograms walks programs that nobody thought of.
func TestTheModelWithDrawnPrograms(t *testing.T) {
	t.Parallel()
	for seed := range int64(8) {
		t.Run(strconv.FormatInt(seed, 10), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewSource(seed))
			for range 12 {
				m := drawnModel(r)
				if n, wrong := m.walk(walkedAtMost() / 5); wrong != "" && wrong != tooManyStates {
					t.Errorf("%s, after %d states: %s", m.String(), n, wrong)
				}
			}
		})
	}
}

// drawnModel draws a program with two or three goroutines and the machine under it.
func drawnModel(r *rand.Rand) sleepModel {
	n := 2 + r.Intn(2)
	program := []string{}
	for g := range n {
		text := ""
		if g == 0 {
			text = "12"[:n-1]
		}
		pinned := false
		for range 1 + r.Intn(4) {
			switch r.Intn(11) {
			case 0, 1:
				text += "p"
			case 2, 3:
				text += string(rune('A' + r.Intn(n)))
			case 4:
				text += "y"
			case 5, 6:
				text += map[bool]string{true: "U", false: "P"}[pinned]
				pinned = !pinned
			case 7:
				text += "h"
			case 8:
				text += "f"
			case 9:
				text += "c"
			case 10:
				text += "x"
			}
		}
		program = append(program, text)
	}
	m := sleepModel{places: 1 + r.Intn(3), more: r.Intn(3), minds: r.Intn(3) == 0, awake: r.Intn(2) == 0, program: program}
	m.helps = m.minds && r.Intn(2) == 0
	if r.Intn(2) == 0 {
		m.limit = 1 + r.Intn(3)
	}
	if m.awake && m.limit != 0 {
		m.limit = max(m.limit, m.places)
	}
	return m
}

// TestTheModelFindsMistakes: with something left out that the scheduler needs, or done in another order, a small program
// comes to a state that is wrong. Without the mistake the same walk finds nothing.
func TestTheModelFindsMistakes(t *testing.T) {
	t.Parallel()
	const (
		left     = "a goroutine waits in a queue while a worker sleeps"
		freed    = "a goroutine waits in a queue, and a place is free"
		silent   = "every goroutine waits, and nobody says so"
		early    = "a goroutine can run, and the program ends since all wait"
		noThread = "there is a thread for a goroutine, and whoever looks for one does not find it"
	)
	tried := map[string]bool{}
	for _, c := range []struct {
		mistake string
		program string
		on      sleepModel
		want    string
	}{
		{"a free place is filled by nobody", "1P|f", sleepModel{places: 1, more: 1, awake: true}, silent},
		{"a goroutine that gave its turn away wakes nobody", "1yf|f", sleepModel{places: 2, awake: true}, left},
		{"a pinned one in the queue waits for a thread of another", "12Bf|Pp|f", sleepModel{places: 2, awake: true}, freed},
		{"a pinned one comes with another from the queue of all", "12pBy|PAp|yf", sleepModel{places: 2}, freed},
		{"a pinned one waits in the queue of a worker", "1pBf|PAp", sleepModel{places: 1, more: 1, limit: 2, minds: true}, noThread},
		{"a pinned one leaves its place without a look at the queues", "1pP|P", sleepModel{places: 1, more: 1}, silent},
		{"a second worker reports as well", "1p|PpA", sleepModel{places: 2, more: 1}, "two workers report at once that every goroutine waits"},
		{"a thread is told to end while another worker gives it a place", "1f|fp", sleepModel{places: 1, more: 1, minds: true, helps: true, awake: true}, "a worker counts as one that searches, and none does"},
		{"a thread that ends counts until it is gone", "1P|f", sleepModel{places: 1}, noThread},
		{"a worker is forgotten while another one gives it a thread", "1P|fy", sleepModel{places: 1, more: 1, minds: true, awake: true}, silent},
		{"a worker sleeps without a second look", "1f|P", sleepModel{places: 2, more: 1}, left},
		{"a worker that retires does not see that it was the last", "1hp|hA", sleepModel{places: 1, more: 1, minds: true, awake: true}, silent},
		{"a worker that retires gives its goroutines away once it is gone", "1h|P", sleepModel{places: 1, more: 1, minds: true, awake: true}, early},
		{"one more stands in only when a worker is found held up", "12f|yp|P", sleepModel{places: 1, more: 1, limit: 2, minds: true}, freed},
		{"the count is not read again before the report", "1yBy|Pp", sleepModel{places: 1, more: 2, awake: true}, early},
		{"the mark comes after the look", "12x|c|", sleepModel{places: 1, more: 1, limit: 3}, freed},
		{"what comes with another from the queue of all wakes nobody", "12y|Ay|yf", sleepModel{places: 2, more: 1}, left},
		{"who ends a thread does not look again", "12h|p|hB", sleepModel{places: 1, more: 1, minds: true, awake: true}, silent},
		{"who finds no place does not look for one that waits in C", "1c|", sleepModel{places: 1, more: 1}, freed},
		{"who finds no thread does not look for a pinned one", "1pBf|PAp", sleepModel{places: 2, awake: true}, freed},
		{"who finds no thread does not look for one that waits in C", "12xx|xc|", sleepModel{places: 1, more: 1, limit: 2}, freed},
		{"who finds no thread does not look for one that rests", "12f|Pyf|f", sleepModel{places: 3, awake: true}, freed},
		{"who finds no thread does not see that one ends", "12P|pfp|Pyf", sleepModel{places: 2}, freed},
		{"who finds no thread leaves what waits to those who are awake", "12yf|y|f", sleepModel{places: 3, limit: 3, minds: true, awake: true}, left},
		{"who finds no thread looks who is awake before others may search", "1Ppp|AB", sleepModel{places: 1, minds: true, helps: true}, silent},
		{"who found something wakes nobody", "12f|f|f", sleepModel{places: 3, awake: true}, left},
		{"who gives a place to a pinned one does not look again", "12yf|Pyf|f", sleepModel{places: 3, awake: true}, left},
		{"who hands on its place leaves its thread idle", "12f|Pyf|f", sleepModel{places: 3, awake: true}, freed},
		{"who has tried for all does not look again", "1Ppp|AB", sleepModel{places: 1, minds: true, helps: true}, silent},
		{"who waits in C does not look at the queues", "1c|", sleepModel{places: 1, more: 1}, freed},
		{"who woke nobody does not look again", "1Py|f", sleepModel{places: 2, more: 2, limit: 1, minds: true}, silent},
	} {
		tried[c.mistake] = true
		t.Run(c.mistake, func(t *testing.T) {
			t.Parallel()
			m := c.on
			m.program = strings.Split(c.program, "|")
			if n, wrong := m.walk(walkedAtMost()); wrong != "" && wrong != tooManyStates {
				t.Errorf("without the mistake, after %d states: %s", n, wrong)
			}
			m.mistake = c.mistake
			n, wrong := m.walk(0)
			t.Logf("%s: %d states", m.String(), n)
			if wrong != c.want {
				t.Errorf("%s, after %d states: got %q, want %q", m.String(), n, wrong, c.want)
			}
		})
	}
	// Each one that the model can make stands in the table.
	text, err := os.ReadFile("sleep_model_test.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range strings.Split(string(text), "m.mistake ")[1:] {
		if of, name, _ := strings.Cut(part, " \""); of == "==" || of == "!=" {
			if name, _, _ = strings.Cut(name, "\""); !tried[name] {
				t.Errorf("no program shows what comes of it where %s", name)
			}
		}
	}
}
