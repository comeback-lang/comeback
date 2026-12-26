package tests

import (
	"strconv"
	"strings"
	"testing"
)

// This file is a model of how the workers of runtime/sched.cb sleep and wake each other, and the
// test walks every order in which their steps can come. No goroutine may be left in a queue while
// a worker sleeps: such a program stands still, and no run of it can be counted on to show that.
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
	look1                  // anyWaits: the queue of all
	look2                  // anyWaits: the queues of the workers
)

const (
	modelWorkers    = 3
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
	leaves   bool  // nextOf was called by leave
	searches bool
	away     bool
	woken    bool
	i        uint8 // of a walk over the workers
	back     uint8 // where wakeOne returns to
	from     uint8 // who called anyWaits: sleeping for find, wake1 for wakeOne
	more     row
}

type modelState struct {
	all       row
	queue     [modelWorkers]row
	workers   [modelWorkers]modelWorker
	asleep    int8
	searching int8
	step      [modelGoroutines]uint8 // how far each goroutine is
}

type sleepModel struct {
	workers int
	refused int  // the system gives this worker no thread; 0 for none
	awake   bool // the others are looking for work at the start; else they have no thread yet
	// What each goroutine does: a number starts that goroutine, y gives the turn away, f computes
	// for ever, and at the end of the text it ends.
	program []string
	mistake string
}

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
		s.step[g]++
		switch op {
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
		if w.leaves && w.before != 0 { // leave: a goroutine that gave its turn away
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
		if w.before != 0 {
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
			w.away, w.at = false, awake1
		}
	case awake1:
		s.asleep--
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
		w.at = wake6
	case wake6:
		o := &s.workers[w.i]
		switch {
		case o.at != noThread:
			o.woken = true
		case m.refused == int(w.i) && m.refused != 0:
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

// looked goes on where anyWaits was called.
func (m *sleepModel) looked(w *modelWorker, waits bool) {
	w.i = 0
	switch {
	case w.from == wake1 && waits:
		w.at = wake1
	case w.from == wake1:
		w.at = w.back
	case waits && m.mistake != "a worker sleeps without a second look":
		w.at = returning
	default:
		w.at = sleeping
	}
	w.from = 0
}

// wrong says what is wrong with a state in which nothing moves any more.
func (m *sleepModel) wrong(s modelState) string {
	waits := s.all.size()
	asleep := 0
	for i := range m.workers {
		waits += s.queue[i].size()
		if s.workers[i].away {
			asleep++
		}
	}
	switch {
	case waits > 0 && asleep > 0:
		return "a goroutine waits in a queue while a worker sleeps"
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
	first := modelState{}
	for i := 1; i < m.workers; i++ {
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
		moved := false
		for k := range m.workers {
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

// models returns the ways in which a program of the model is walked.
func models(program []string) []sleepModel {
	return []sleepModel{
		{workers: 2, program: program},
		{workers: 3, program: program},
		{workers: 3, program: program, awake: true},
		{workers: 3, program: program, refused: 1},
	}
}

func (m *sleepModel) String() string {
	text := strings.Join(m.program, "|") + " with " + strconv.Itoa(m.workers) + " workers"
	if m.awake {
		text += ", all awake"
	}
	if m.refused != 0 {
		text += ", one without a thread"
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
