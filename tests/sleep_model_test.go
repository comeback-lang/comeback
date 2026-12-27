package tests

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// This file is a model of how the workers of runtime/sched.cb sleep and wake each other, and the
// test walks every order in which their steps can come. No goroutine may be left in a queue while
// a worker sleeps: such a program stands still, and no run of it can be counted on to show that.
// Where every goroutine waits for another one the program ends with a report. It must not be missing
// then, whichever worker is the last one awake, and must not come as long as a goroutine can run.
//
// A step is one atomic operation of the scheduler, or one section under a lock. The places have the
// names of the functions they stand in. What only decides how fast the scheduler is, such as how
// many workers search at a time and in which order, is left open, so every way of doing it is
// walked. When sched.cb changes in one of these functions, the model has to be changed with it.

// The places at which a worker can stand.
const (
	noThread  uint8 = iota // nobody has woken it yet
	running                // the goroutine carries out its next step
	putting                // launch: put
	ownQueue               // take
	shared                 // takeShared
	sharing                // takeShared: what came with the first is put into the own queue
	settling               // settle
	settled                // the next goroutine begins, or find does
	mayStart               // find: whether to search
	searching              // fromOthers, steal
	stolen                 // steal: the end of the own queue
	calming                // calm
	away                   // find: w.away = 1
	counting               // find: s.both + 1
	stopping               // find: s.searching - 1
	returning              // find: w.away from 1 to 0, since something waits
	awake1                 // find: s.both - 1
	awake2                 // find: s.searching + 1
	sleeping               // sleep
	wake1                  // wakeOne: workersOf
	wake2                  // wakeOne: s.searching is read
	wake3                  // wakeOne: s.searching from 0 to 1
	wake4                  // wakeOne: w.away of one worker after the other
	wake5                  // wakeOne: s.both - 1
	wake6                  // wake
	wake7                  // wakeOne: s.searching - 1
	retire1                // retires: take
	retire2                // retires: putAll
	retire3                // retires: s.both and s.holds are read
	retire3b               // retires: s.both - oneWorker, where it is still what was read
	retire4                // retires: w.away = retired
	retire5                // retires: s.searching - 1
	verify                 // lastAwake: s.both is read again
	stand1                 // standIn, by the monitor: s.holds + 1, where no worker sleeps
	stand2                 // standIn: s.searching + 1
	stand3                 // standIn: s.both + oneWorker
	stand4                 // standIn: w.away = awake
	stand5                 // standIn: wake
	stand6                 // standIn, without a thread: w.away = retired
	stand7                 // standIn, without a thread: s.both - oneWorker
	stand8                 // standIn, without a thread: calm
	stand9                 // standIn, without a thread: lastAwake
	unheld                 // watch: s.holds - 1
	watched                // the monitor has done what it does in the model
	minding                // watch: a worker is held up, or no longer
	mind1                  // watch: s.holds + 1
	mind2                  // watch: whether one more is to stand in
	look1                  // anyWaits: the queue of all
	look2                  // anyWaits: the queues of the workers
)

const (
	modelWorkers    = 4 // with the one that stands in, and the monitor behind them
	modelGoroutines = 5
	modelRing       = 2 // places in the queue of a worker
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

func (r *row) pop() uint8 {
	g := r[0]
	copy(r[:], r[1:])
	r[len(r)-1] = 0
	return g
}

func (r *row) popLast() uint8 {
	at := r.size() - 1
	g := r[at]
	r[at] = 0
	return g
}

type modelWorker struct {
	at       uint8
	runs     uint8 // the goroutine that has the worker
	next     uint8 // the one that was found or started
	before   uint8 // the one that has just left, if it is to run again
	parks    bool  // the one that has just left waits for another one
	leaves   bool  // nextOf was called by leave
	searches bool
	last     bool // no other worker was awake when this one stopped to count as such
	stale    bool // a worker was woken since
	away     bool
	retired  bool
	woken    bool
	held     bool // the monitor counts it as one that is held up
	count    int8 // how many workers there were, and how many of them asleep, when it read that
	asleep   int8
	i        uint8 // of a walk over the workers
	back     uint8 // where wakeOne returns to
	from     uint8 // who called anyWaits: sleeping for find, wake1 for wakeOne, or retire5, or stand9
	more     row
}

type modelState struct {
	all       row
	queue     [modelWorkers]row
	workers   [modelWorkers]modelWorker
	count     int8 // how many workers there are
	asleep    int8
	searching int8
	holds     int8
	step      [modelGoroutines]uint8 // how far each goroutine is
	parked    [modelGoroutines]bool  // it waits for another one, on nobody's stack
	signals   [modelGoroutines]int8  // how often it was signalled before it waited
	locked    bool                   // the lock of what they wait at
	reported  bool                   // a worker ends the program, since every goroutine waits
	early     bool                   // and one of them can run
	twice     bool                   // another one does so as well
	refused   bool                   // the system has refused a thread, where it does so once
}

type sleepModel struct {
	workers int
	refused int  // the system gives this worker no thread; 0 for none
	awake   bool // the others are looking for work at the start; else they have no thread yet
	stands  bool // the last worker is one that stands in, once the monitor has it do so
	minds   bool // the monitor does so where it sees that a worker is held up, as often as it does
	// What each goroutine does: a number starts that goroutine, y gives the turn away, f computes
	// for ever, h for a while, p waits until it is signalled, A signals goroutine 0, B goroutine 1 and so on, and at
	// the end of the text it ends.
	program []string
	mistake string
}

// tooMany reports whether more workers run than are to.
func (m *sleepModel) tooMany(s *modelState) bool {
	base := m.workers
	if m.stands {
		base--
	}
	return int(s.count) > base+int(s.holds)
}

// woke notes that the number of those who sleep has changed because one was woken or came back.
func (s *modelState) woke() {
	for i := range s.workers {
		s.workers[i].stale = s.workers[i].stale || s.workers[i].last
	}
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

// gone notes what a worker sees when it stops to count as awake.
func (w *modelWorker) gone(s *modelState) { w.last, w.stale = s.count == s.asleep, false }

// after returns the states that one step of worker k can lead to.
func (m *sleepModel) after(s modelState, k int) []modelState {
	w := &s.workers[k]
	own := &s.queue[k]
	wakeOne := func(back uint8) { w.at, w.back = wake1, back }
	look := func(from uint8) { w.at, w.from = look1, from }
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
		for i := range m.workers {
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
	case noThread:
		return nil
	case running:
		g := w.runs - 1
		text := m.program[g]
		if int(s.step[g]) == len(text) {
			w.runs, w.leaves, w.at = 0, true, ownQueue
			break
		}
		op := text[s.step[g]]
		if op == 'f' {
			return nil
		}
		if s.locked && (op == 'p' || op >= 'A' && op <= 'Z') {
			return nil
		}
		s.step[g]++
		if op >= 'A' && op <= 'Z' {
			if to := op - 'A'; s.parked[to] {
				s.parked[to] = false
				w.next, w.at = to+1, putting
			} else {
				s.signals[to]++
			}
			break
		}
		switch op {
		case 'h':
		case 'p':
			if s.signals[g] > 0 {
				s.signals[g]--
				break
			}
			s.locked = true // until it has left its stack
			w.before, w.runs, w.parks, w.leaves, w.at = w.runs, 0, true, true, ownQueue
		case 'y':
			waits := s.all.size()
			for i := range m.workers {
				waits += s.queue[i].size()
			}
			if waits > 0 {
				w.before, w.runs, w.leaves, w.at = w.runs, 0, true, ownQueue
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
		wakeOne(running)
	case ownQueue:
		if !w.leaves && m.tooMany(&s) {
			other := s
			other.workers[k].at = retire1
			if m.mistake == "a worker that retires gives its goroutines away once it is gone" {
				other.workers[k].at = retire3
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
				wakeOne(w.at)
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
				wakeOne(settled)
			}
		}
	case settled:
		if w.next == 0 {
			w.at = ownQueue // find, by a worker that does not search
			break
		}
		w.runs, w.next, w.at = w.next, 0, running
	case mayStart:
		if !w.searches {
			other := s
			other.workers[k].at = away
			others = append(others, other)
			w.searches = true
			s.searching++
		}
		w.at = searching
	case searching:
		// It may find nothing where there is something, since it looks at one after the other.
		for i := range m.workers {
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
		w.at = away
	case stolen:
		for w.more.size() > 0 {
			own.push(w.more.pop())
		}
		w.at = calming
	case calming:
		s.searching--
		w.searches, w.at = false, settled
		if s.searching == 0 && m.mistake != "who found something wakes nobody" {
			wakeOne(settled)
		}
	case away:
		w.away, w.at = true, counting
	case counting:
		s.asleep++
		w.gone(&s)
		if w.searches {
			w.at = stopping
		} else {
			look(sleeping)
		}
	case stopping:
		s.searching--
		look(sleeping)
	case returning:
		w.at = sleeping
		if w.away {
			w.away, w.last, w.stale, w.at = false, false, false, awake1
		}
	case awake1:
		s.asleep--
		s.woke()
		w.at = awake2
	case awake2:
		s.searching++
		w.searches, w.at = true, ownQueue
	case sleeping:
		if !w.woken {
			return nil
		}
		w.woken, w.searches, w.at = false, true, ownQueue

	case wake1:
		w.at = wake2
		if s.asleep == 0 {
			w.at = w.back
		}
	case wake2:
		w.at = wake3
		if s.searching != 0 {
			w.at = w.back
		}
	case wake3:
		if s.searching != 0 {
			w.at = w.back
			break
		}
		s.searching = 1
		w.i, w.at = 0, wake4
	case wake4:
		switch {
		case int(w.i) == m.workers:
			w.i, w.at = 0, wake7
		case s.workers[w.i].away:
			s.workers[w.i].away = false
			w.at = wake5
		default:
			w.i++
		}
	case wake5:
		s.asleep--
		s.woke()
		w.at = wake6
	case wake6:
		o := &s.workers[w.i]
		switch {
		case o.at != noThread:
			o.woken = true
		case m.refused == int(w.i) && m.refused != 0:
			s.count--
			w.i++
			w.at = wake4
			return append(others, s)
		default:
			o.searches, o.at = true, ownQueue
		}
		w.i, w.at = 0, w.back
	case wake7:
		s.searching--
		if m.mistake == "who woke nobody does not look again" {
			w.at = w.back
		} else {
			look(wake1)
		}
	case retire1:
		w.at = retire3
		if m.mistake == "a worker that retires gives its goroutines away once it is gone" {
			w.at = retire4
		}
		if own.size() > 0 {
			w.next, w.at = own.pop(), retire2
		}
	case retire2:
		s.all.push(w.next)
		w.next, w.at = 0, retire1
	case retire3:
		if !m.tooMany(&s) {
			w.at = ownQueue
			break
		}
		w.count, w.asleep, w.at = s.count, s.asleep, retire3b
	case retire3b:
		same := w.count == s.count && w.asleep == s.asleep
		if w.count, w.asleep = 0, 0; !same {
			w.at = retire3
			break
		}
		s.count--
		w.gone(&s)
		w.at = retire4
		if m.mistake == "a worker that retires gives its goroutines away once it is gone" {
			w.at = retire1
		}
	case retire4:
		w.retired, w.at = true, retire5
	case retire5:
		if w.searches {
			w.searches = false
			s.searching--
		}
		look(retire5)
	case verify:
		reports := !w.stale || m.mistake == "the count is not read again before the report"
		w.last, w.stale, w.at = false, false, sleeping
		switch {
		case reports && s.reported:
			// The first one ends the program in its own time, and this one does nothing any more.
			s.twice = m.mistake == "a second worker reports as well"
			w.at = watched
		case reports:
			waits, held := m.left(&s)
			s.reported, s.early, w.at = true, waits+held > 0, watched
		case k == m.workers:
			w.at = m.home()
		}

	// The monitor, which looks again and again for workers that are held up. A look that finds
	// nothing to do is no step.
	case minding:
		last := &s.workers[m.workers-1]
		for i := range m.workers {
			o := &s.workers[i]
			holds := m.holdsUp(&s, i)
			if o.held && !holds {
				other := s
				other.workers[i].held = false
				other.holds--
				others = append(others, other)
			}
			misses := m.workers-1+int(s.holds) > int(s.count) && last.retired
			if m.mistake == "one more stands in only when a worker is found held up" {
				misses = false
			}
			if holds && s.asleep == 0 && (!o.held || misses) {
				other := s
				other.workers[k].i, other.workers[k].count, other.workers[k].at = uint8(i), s.count, mind1
				others = append(others, other)
			}
		}
		return others
	case mind1:
		if o := &s.workers[w.i]; !o.held {
			o.held = true
			s.holds++
		}
		w.i, w.at = 0, mind2
	case mind2:
		w.at = minding
		if int(w.count) < m.workers-1+int(s.holds) && s.workers[m.workers-1].retired {
			w.at = stand2
		}
		w.count = 0

	// Or the monitor stands in for a worker once and takes that back at any time later.
	case stand1:
		if s.asleep != 0 {
			return nil
		}
		s.holds++
		w.at = stand2
	case stand2:
		s.searching++
		w.at = stand3
	case stand3:
		s.count++
		s.woke()
		w.at = stand4
	case stand4:
		s.workers[m.workers-1].retired = false
		w.at = stand5
	case stand5:
		w.at = m.home()
		if o := &s.workers[m.workers-1]; m.refused == m.workers-1 && m.refused != 0 && !s.refused {
			s.refused, w.at = m.minds, stand6
		} else if o.at == noThread {
			o.searches, o.at = true, ownQueue
		} else {
			o.woken = true
		}
	case stand6:
		s.workers[m.workers-1].retired = true
		w.at = stand7
	case stand7:
		s.count--
		w.gone(&s)
		w.at = stand8
	case stand8:
		s.searching--
		w.at = stand9
		if s.searching == 0 {
			wakeOne(stand9)
		}
	case stand9:
		look(stand9)
	case unheld:
		s.holds--
		w.at = watched
	case watched:
		return nil

	case look1:
		w.i, w.at = 0, look2
		if s.all.size() > 0 {
			m.looked(w, true)
		}
	case look2:
		switch {
		case int(w.i) == m.workers:
			m.looked(w, false)
		case s.queue[w.i].size() > 0:
			m.looked(w, true)
		default:
			w.i++
		}
	}
	return append(others, s)
}

// home returns where the monitor goes on once it is done with a worker that stands in.
func (m *sleepModel) home() uint8 {
	if m.minds {
		return minding
	}
	return unheld
}

// looked goes on where anyWaits was called.
func (m *sleepModel) looked(w *modelWorker, waits bool) {
	w.i = 0
	switch {
	case w.from == wake1 && waits:
		w.at = wake1
	case w.from == wake1:
		w.at = w.back
	case waits && w.from == retire5:
		w.last, w.stale = false, false
		w.at, w.back = wake1, sleeping
	case waits && w.from == stand9:
		w.last, w.stale, w.at = false, false, m.home()
	case waits && m.mistake != "a worker sleeps without a second look":
		w.at = returning
	case w.last && !(w.from == retire5 && m.mistake == "a worker that retires does not see that it was the last"):
		w.at = verify
	case w.from == stand9:
		w.last, w.stale, w.at = false, false, m.home()
	default:
		w.last, w.stale, w.at = false, false, sleeping
	}
	w.from = 0
}

// left counts the goroutines that wait in a queue, and the workers that have one that can run.
func (m *sleepModel) left(s *modelState) (int, int) {
	waits, held := s.all.size(), 0
	for i := range m.workers {
		w := &s.workers[i]
		waits += s.queue[i].size()
		if w.runs != 0 || w.next != 0 || w.before != 0 && !w.parks || w.more.size() > 0 {
			held++
		}
	}
	return waits, held
}

// wrong says what is wrong with a state in which nothing moves any more.
func (m *sleepModel) wrong(s modelState) string {
	waits, _ := m.left(&s)
	asleep, stopped := 0, 0
	for i := range m.workers {
		w := &s.workers[i]
		if w.away {
			asleep++
		}
		if w.away || w.retired || w.at == noThread {
			stopped++
		}
	}
	switch {
	case s.early:
		return "a goroutine can run, and the program ends since all wait"
	case s.twice:
		return "two workers report at once that every goroutine waits"
	case s.reported:
		return ""
	case stopped == m.workers:
		return "every goroutine waits, and nobody says so"
	case waits > 0 && asleep > 0:
		return "a goroutine waits in a queue while a worker sleeps"
	case waits > 0 && m.minds && s.workers[m.workers-1].retired:
		return "a goroutine waits in a queue, and nobody stands in for the worker that is held up"
	case asleep != int(s.asleep):
		return "the number of the workers that sleep is wrong"
	case s.searching != 0:
		return "a worker counts as one that searches, and none does"
	}
	return ""
}

// walk goes through every state that can be reached, and returns how many there are and what is
// wrong with one of them.
func (m *sleepModel) walk() (int, string) {
	first := modelState{count: int8(m.workers)}
	if m.stands {
		first.count--
		first.workers[m.workers-1].retired = true
		first.workers[m.workers].at = stand1
		if m.minds {
			first.workers[m.workers].at = minding
		}
	}
	for i := 1; i < int(first.count); i++ {
		if w := &first.workers[i]; m.awake {
			w.at, w.searches = ownQueue, true
			first.searching++
		} else {
			w.away = true
			first.asleep++
		}
	}
	first.workers[0].at, first.workers[0].runs = running, 1
	seen := map[modelState]bool{first: true}
	for todo := []modelState{first}; len(todo) > 0; {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		moved, all := false, m.workers
		if m.stands {
			all++
		}
		for k := range all {
			for _, next := range m.after(s, k) {
				moved = true
				if w := &next.workers[k]; w.at < wake1 {
					w.back = 0
				}
				if !seen[next] {
					seen[next] = true
					todo = append(todo, next)
				}
			}
		}
		if !moved {
			if what := m.wrong(s); what != "" {
				return len(seen), what
			}
		}
	}
	return len(seen), ""
}

// The programs of the model. Goroutine 0 is the one that runs `main`.
var sleepPrograms = [][]string{
	{"1yf", "f"},
	{"12yf", "yf", "yf"},
	{"12yf", "y", "f"},
	{"12f", "yf", "yf"},
	{"123f", "", "", ""},
}

// waitPrograms are those in which goroutines wait for each other, and where all do in the end.
var waitPrograms = [][]string{
	{"p"},
	{"1pp", "A"},
	{"1pBp", "ApA"},
	{"12ppp", "A", "A"},
	{"12pp", "yA", "p"},
	{"12yp", "Cp", "p"},
	{"1pp", "2yA", "A"},
}

// heldPrograms are those in which goroutines hold their worker up while others wait.
var heldPrograms = [][]string{
	{"1h2f", "", ""},
	{"1h2hf", "h", ""},
	{"12hf", "hy", "h"},
	{"1hpf", "hA"},
}

// heldModels returns the ways in which one of them is walked. With three workers that is done for the
// first program, and for the others where the tests are run for longer.
func heldModels(program []string) []sleepModel {
	two := []sleepModel{
		{workers: 2, program: program, stands: true, minds: true},
		{workers: 2, program: program, stands: true, minds: true, refused: 1},
	}
	if program[0] != heldPrograms[0][0] && os.Getenv("CB_STRESS") == "" {
		return two
	}
	return append(two, []sleepModel{
		{workers: 3, program: program, stands: true, minds: true},
		{workers: 3, program: program, stands: true, minds: true, refused: 2},
	}...)
}

// models returns the ways in which a program of the model is walked.
func models(program []string) []sleepModel {
	return []sleepModel{
		{workers: 2, program: program},
		{workers: 3, program: program},
		{workers: 3, program: program, awake: true},
		{workers: 3, program: program, refused: 1},
	}
}

// waitModels returns the ways in which a program is walked whose goroutines wait for each other. The
// walks with three workers have millions of states each: of those with more than four steps one is
// walked, and the others where the tests are run for longer, as in `just stress`.
func waitModels(program []string) []sleepModel {
	two := []sleepModel{
		{workers: 2, program: program},
		{workers: 2, program: program, stands: true},
		{workers: 2, program: program, stands: true, refused: 1},
	}
	if len(strings.Join(program, "")) > 4 && os.Getenv("CB_STRESS") == "" {
		if program[1] != "yA" {
			return two
		}
		return append(two, sleepModel{workers: 3, program: program, stands: true})
	}
	return append(two, []sleepModel{
		{workers: 3, program: program},
		{workers: 3, program: program, stands: true},
		{workers: 3, program: program, stands: true, awake: true},
		{workers: 3, program: program, stands: true, refused: 1},
		{workers: 3, program: program, stands: true, refused: 2},
	}...)
}

func (m *sleepModel) String() string {
	text := strings.Join(m.program, "|") + " with " + strconv.Itoa(m.workers) + " workers"
	if m.awake {
		text += ", all awake"
	}
	if m.refused != 0 {
		text += ", worker " + strconv.Itoa(m.refused) + " without a thread"
	}
	if m.stands {
		text += ", the last of which stands in"
	}
	if m.minds {
		text += " where one is held up"
	}
	return text
}

// TestNoGoroutineIsLeftWhileAWorkerSleeps walks the model.
func TestNoGoroutineIsLeftWhileAWorkerSleeps(t *testing.T) {
	all := 0
	for _, program := range sleepPrograms {
		for _, m := range models(program) {
			states, wrong := m.walk()
			all += states
			t.Logf("%s: %d states", m.String(), states)
			if wrong != "" {
				t.Errorf("%s: %s", m.String(), wrong)
			}
		}
	}
	if all < 1000000 {
		t.Errorf("the model has only %d states, so it walks less than it did", all)
	}
}

// TestOneMoreStandsInWhereOneIsHeldUp walks the model with goroutines that do not give their turn
// away, for a while or for ever.
func TestOneMoreStandsInWhereOneIsHeldUp(t *testing.T) {
	mistakes := 0
	for _, program := range heldPrograms {
		for _, m := range heldModels(program) {
			states, wrong := m.walk()
			t.Logf("%s: %d states", m.String(), states)
			if wrong != "" {
				t.Errorf("%s: %s", m.String(), wrong)
			}
			m.mistake = "one more stands in only when a worker is found held up"
			if _, wrong = m.walk(); wrong != "" {
				t.Logf("%s, where %s: %s", m.String(), m.mistake, wrong)
				mistakes++
			}
		}
	}
	if mistakes < 4 {
		t.Errorf("the model finds it in %d walks only when one more stands in only once", mistakes)
	}
}

// TestTheProgramEndsWhereAllWait walks the model with goroutines that wait for each other.
func TestTheProgramEndsWhereAllWait(t *testing.T) {
	all := 0
	for _, program := range waitPrograms {
		for _, m := range waitModels(program) {
			states, wrong := m.walk()
			all += states
			t.Logf("%s: %d states", m.String(), states)
			if wrong != "" {
				t.Errorf("%s: %s", m.String(), wrong)
			}
		}
	}
	if all < 1000000 {
		t.Errorf("the model has only %d states, so it walks less than it did", all)
	}
	for _, mistake := range []string{
		"the count is not read again before the report",
		"a worker that retires gives its goroutines away once it is gone",
		"a worker that retires does not see that it was the last",
		"a second worker reports as well",
	} {
		found := []string{}
		for _, program := range waitPrograms {
			for _, m := range waitModels(program) {
				if m.mistake = mistake; m.workers > 2 {
					continue
				}
				if _, wrong := m.walk(); wrong != "" {
					found = append(found, m.String()+": "+wrong)
				}
			}
		}
		t.Logf("%s: %s", mistake, strings.Join(found, "; "))
		if len(found) == 0 {
			t.Errorf("the model does not find it when %s", mistake)
		}
	}
}

// TestTheModelFindsMistakes: with a wakeup left out that the scheduler needs, one of the programs
// is left with a goroutine that nobody runs.
func TestTheModelFindsMistakes(t *testing.T) {
	for _, mistake := range []string{
		"a worker sleeps without a second look",
		"who woke nobody does not look again",
		"who found something wakes nobody",
		"what comes with another from the queue of all wakes nobody",
		"a goroutine that gave its turn away wakes nobody",
	} {
		found := []string{}
		for _, program := range sleepPrograms {
			for _, m := range models(program) {
				m.mistake = mistake
				if _, wrong := m.walk(); wrong != "" {
					found = append(found, m.String())
				}
			}
		}
		t.Logf("%s: %s", mistake, strings.Join(found, "; "))
		if len(found) == 0 {
			t.Errorf("the model does not find it when %s", mistake)
		}
	}
}
