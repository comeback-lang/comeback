"""How LLDB shows the values of a program that was built by cb.

The debug information describes every type as the struct that it is in memory. The formatters here
show what the program means by it: a string as its text, a map as its entries, an optional as what
it holds or `none`, a union as the value that is there. A type is known by the name that the
program gives it (`[]int`, `map[string]int`, `Point?`) and by the fields that cb gives it.

A variable has room in the frame before the program gives it a value, and after its value was given
away: what lies there then may be anything. So nothing here is trusted. A length that no memory
has, a tag that names no alternative, an address that cannot be read: each gives the words in
NOTHING, and never an error or a list without an end.
"""

import json
import os
import re

import lldb

NOTHING = "(no value here)"

LARGEST = 1 << 40  # no value takes as many bytes
TEXT = 1000        # how many bytes of a text are shown
ITEMS = 8          # how many elements are named in one line
WIDTH = 120        # how long such a line becomes, about
DEPTH = 3          # how many values inside of each other are written into one line
ENTRIES = 100000   # how many places of a map are looked through
MANY = 2000        # how many goroutines are listed beside those that run
BELOW = 4096       # how much of a stack is read below the record of its goroutine
RECORD = 128       # how much of the record, which has more that no debugger needs

FUNCTIONS = ("func(", "mutating func(", "once func(")


# ---- Which type it is


def chain(t):
    """Yields a type, and what it is another name for, down to the type itself."""
    while t.IsTypedefType():
        yield t
        t = t.GetTypedefedType()
    yield t


def fields(t):
    return [t.GetFieldAtIndex(i).GetName() for i in range(t.GetNumberOfFields())]


def shape(t):
    """Returns which of the types of comeback a type is, or None for one that LLDB shows well itself."""
    if t.IsReferenceType():
        t = t.GetDereferencedType()
    of_c = (t.GetName() or "").startswith("c.")
    for t in chain(t):
        name = t.GetName() or ""
        if t.IsTypedefType():
            if name.startswith("shared "):
                return "shared"
            if name.startswith("*"):
                return "pointer"
            if name.startswith("[") and name[1:2].isdigit():
                return "array"
            if name == "rune" and not of_c:  # `c.int` is no character, and both are an `int32`
                return "rune"
    if t.GetTypeClass() != lldb.eTypeClassStruct:
        return None
    names = fields(t)
    if names == ["is", "held"] and t.GetFieldAtIndex(0).GetType().GetTypeClass() == lldb.eTypeClassEnumeration:
        return "choice"
    if names == ["table", "data"] and t.GetFieldAtIndex(0).GetType().GetPointeeType().GetName() == "method table":
        return "interface"
    if name.startswith(FUNCTIONS):
        return "func"
    if name.endswith("?"):
        return "optional" if names[0] == "some" else "dense"
    if name == "string":
        return "string"
    if name.startswith("[]"):
        return "slice"
    if name.startswith("map["):
        return "map"
    if name.startswith(("chan ", "chan<- ", "<-chan ")):
        return "chan"
    return None


def known(t, _):
    """Says of which types the line beside the name is written here."""
    return shape(t) is not None


def struct(t, _):
    """Says which types are structs of the program, for an editor, where each has one line until it is opened."""
    return shape(t) is None and not t.IsReferenceType() and t.GetCanonicalType().GetTypeClass() == lldb.eTypeClassStruct


def referred(t, _):
    """Says which types are places of a struct, known by their address."""
    return t.IsReferenceType() and shape(t) is None and t.GetCanonicalType().GetDereferencedType().GetTypeClass() == lldb.eTypeClassStruct


def opened(t, _):
    """Says of which types the parts are found here: those, and a place that is known by its address."""
    return t.IsReferenceType() or shape(t) not in (None, "array", "rune")


# ---- Reading what is there


def plain(v):
    """Returns a value as it lies in memory, where a reference stands for what it refers to."""
    v = v.GetNonSyntheticValue()
    if v.GetType().IsReferenceType():
        v = v.Dereference().GetNonSyntheticValue()
    return v


def part(v, name):
    return v.GetChildMemberWithName(name).GetNonSyntheticValue()


def number(v, name):
    return part(v, name).GetValueAsSigned(-1)


def address(v, name):
    return part(v, name).GetValueAsUnsigned(0)


def memory(v, at, size):
    """Returns bytes of the program, or None where they cannot be read."""
    if size == 0:
        return b""
    problem = lldb.SBError()
    got = v.GetProcess().ReadMemory(at, size, problem)
    return got if problem.Success() else None


def bounded(v):
    """Returns the length of a string or a slice, or None where the value is none."""
    n, at = number(v, "len"), address(v, "data")
    size = part(v, "data").GetType().GetPointeeType().GetByteSize()
    if n < 0 or n * max(size, 1) > LARGEST or n > 0 and size > 0 and (at == 0 or memory(v, at, 1) is None):
        return None
    if n * size > 0 and memory(v, at + n * size - 1, 1) is None:
        return None
    return n


def quoted(data, more):
    return json.dumps(data.decode("utf-8", "backslashreplace"), ensure_ascii=False) + ("..." if more else "")


def readable(data):
    """Says whether bytes are text that a person reads."""
    try:
        text = data.decode("utf-8")
    except UnicodeDecodeError:
        return False
    return all(c.isprintable() or c in "\r\n\t" for c in text)


def element(v, i):
    """Returns element i of a slice."""
    data = part(v, "data")
    kind = data.GetType().GetPointeeType()
    return v.CreateValueFromAddress("[%d]" % i, data.GetValueAsUnsigned(0) + i * kind.GetByteSize(), kind)


def entries(v):
    """Returns the header of a map and the places of its entries, or None where the value is none."""
    table = part(v, "table")
    if table.GetValueAsUnsigned(0) == 0:
        return table, []
    head = table.Dereference()
    used, live, cap = number(head, "used"), number(head, "live"), number(head, "cap")
    if not 0 <= live <= used <= cap or cap > LARGEST:
        return None
    first = part(head, "entries")
    size, start = first.GetType().GetPointeeType().GetByteSize(), first.GetValueAsUnsigned(0)
    places = []
    for i in range(max(number(head, "first"), 0), min(used, ENTRIES)):
        mark = memory(v, start + i * size, 8)
        if mark is None:
            return None
        if any(mark):  # the hash of an entry that is gone is 0
            places.append(start + i * size)
    return first, places


def entry(v, first, at):
    return v.CreateValueFromAddress("entry", at, first.GetType().GetPointeeType()).GetNonSyntheticValue()


def waiting(v):
    """Returns how many values wait in a channel, how many can, and whether it is closed."""
    record = part(v, "channel")
    if record.GetValueAsUnsigned(0) == 0:
        return None
    record = record.Dereference()
    count, room, closed = number(record, "count"), number(record, "room"), number(record, "closed")
    if not 0 <= count <= room or room > LARGEST or closed not in (0, 1, -1):
        return None
    return count, room, closed != 0


def alternative(v):
    """Returns the name and the value of the alternative that a result or a union holds. The value
    is None for one that takes no room."""
    tag = part(v, "is")
    for member in tag.GetType().GetEnumMembers():
        if member.GetValueAsUnsigned() == tag.GetValueAsUnsigned(255):
            held = part(v, "held").GetChildMemberWithName(member.GetName())
            return member.GetName(), held if held.IsValid() else None
    return None


def concrete(v):
    """Returns the name of the type that an interface value holds, and the value where its type is
    described."""
    table = part(v, "table")
    if table.GetValueAsUnsigned(0) == 0:
        return None
    table = table.Dereference()
    about = part(table, "type")
    if memory(v, about.GetValueAsUnsigned(0), 1) is None:
        return None
    about = about.Dereference()
    length, size = number(about, "length"), number(about, "size")
    name = memory(v, address(about, "name"), length) if 0 < length < 10000 else None
    if name is None:
        return None
    name = name.decode("utf-8", "replace")
    data = part(v, "data")
    at = data.GetValueAsUnsigned(0) if number(table, "boxed") else data.GetLoadAddress()
    if at != lldb.LLDB_INVALID_ADDRESS:
        for t in v.GetTarget().FindTypes(name):
            if t.GetByteSize() == size:
                return name, v.CreateValueFromAddress(name, at, t)
    return name, None


def counted(v):
    """Says whether a shared value is there: the count of its owners stands in the eight bytes before it. The count is
    not shown, since an owner that cb sees to end before the others is left out of it."""
    at = v.GetValueAsUnsigned(0)
    count = memory(v, at - 8, 8) if at > 8 else None
    return count is not None and 0 < int.from_bytes(count, "little") < LARGEST


def empty(v):
    data = v.GetData()
    problem = lldb.SBError()
    return not any(data.ReadRawData(problem, 0, data.GetByteSize()) or b"")


# ---- A value as one line


def words(v, deep=0):
    """Returns a value in one line, as the program would write it where it can be."""
    kind = shape(v.GetType())
    v = plain(v)
    if kind in LINES:
        return LINES[kind](v, deep)
    t = v.GetType().GetCanonicalType()
    form = t.GetTypeClass()
    if form == lldb.eTypeClassStruct:
        if deep >= DEPTH:
            return "{...}"
        parts = (t.GetFieldAtIndex(i).GetName() for i in range(t.GetNumberOfFields()))
        return "{" + listed(lambda i, name: name + ": " + words(v.GetChildAtIndex(i), deep + 1), parts) + "}"
    if form == lldb.eTypeClassBuiltin and t.GetByteSize() == 1 and t.GetBasicType() != lldb.eBasicTypeBool:
        signed = t.GetBasicType() == lldb.eBasicTypeSignedChar
        return str(v.GetValueAsSigned() if signed else v.GetValueAsUnsigned())
    return v.GetValue() or NOTHING


def listed(one, names):
    """Joins the parts of a struct until the line is long enough."""
    out, size = [], 0
    for i, name in enumerate(names):
        if size > WIDTH:
            out.append("...")
            break
        out.append(one(i, name))
        size += len(out[-1]) + 2
    return ", ".join(out)


def several(count, one, deep):
    """Joins the first elements of many."""
    if count and deep >= DEPTH:
        return "..."
    out, size = [], 0
    for i in range(min(count, ITEMS)):
        if size > WIDTH:
            break
        out.append(one(i))
        size += len(out[-1]) + 2
    if len(out) < count:
        out.append("...")
    return ", ".join(out)


def called(name, text):
    """Returns a value with the name of its type in front."""
    return name + text if text.startswith("{") else name + "(" + text + ")"


def content(v):
    """Returns the bytes of a string, as many as are shown of one."""
    n = bounded(v)
    return None if n is None else memory(v, address(v, "data"), min(n, TEXT))


def string_line(v, _):
    n = bounded(v)
    if n is None:
        return NOTHING
    return quoted(memory(v, address(v, "data"), min(n, TEXT)) or b"", n > TEXT)


def slice_line(v, deep):
    n = bounded(v)
    if n is None:
        return NOTHING
    kind = part(v, "data").GetType().GetPointeeType().GetCanonicalType()
    if n > 0 and kind.GetBasicType() == lldb.eBasicTypeUnsignedChar:
        data = memory(v, address(v, "data"), min(n, TEXT)) or b""
        if readable(data):
            return "%d bytes, %s" % (n, quoted(data, n > TEXT))
    line = "[" + several(n, lambda i: words(element(v, i), deep + 1), deep) + "]"
    return line if n <= ITEMS else "%d elements, %s" % (n, line)


def map_line(v, deep):
    found = entries(v)
    if found is None:
        return NOTHING
    first, places = found

    def one(i):
        e = entry(v, first, places[i])
        key = words(part(e, "key"), deep + 1)
        if part(e, "value").GetType().GetByteSize() == 0:
            return key
        return key + ": " + words(part(e, "value"), deep + 1)

    line = "{" + several(len(places), one, deep) + "}"
    return line if len(places) <= ITEMS else "%d entries, %s" % (len(places), line)


def optional_line(v, deep):
    tag = address(v, "some")
    if tag > 1:
        return NOTHING
    if tag == 0:
        return "none"
    value = part(v, "value")
    return words(value, deep) if value.IsValid() else "{}"


def dense_line(v, deep):
    return "none" if empty(v) else words(part(v, "value"), deep)


def choice_line(v, deep):
    found = alternative(v)
    if found is None:
        return NOTHING
    name, held = found
    if " ! " in (" " + (v.GetType().GetCanonicalType().GetName() or "")):
        if name == "error":
            if held is None:
                return "error"
            text = words(held, deep)
            return "error " + (text if shape(held.GetType()) == "interface" else called(held.GetType().GetName(), text))
        return words(held, deep) if held else "success"
    return called(name, words(held, deep)) if held else name + "{}"


def interface_line(v, deep):
    found = concrete(v)
    if found is None:
        return NOTHING
    name, held = found
    return called(name, words(held, deep)) if held else name + "{}"  # a type without a size has no description


def func_line(v, _):
    at = v.GetTarget().ResolveLoadAddress(address(v, "code"))
    name = at.GetFunction().GetName() or at.GetSymbol().GetName()
    return name.split("$")[0] if name else NOTHING  # cb makes a second form of a function that is a value


def array_line(v, deep):
    count = v.GetNumChildren()
    line = "[" + several(count, lambda i: words(v.GetChildAtIndex(i), deep + 1), deep) + "]"
    return line if count <= ITEMS else "%d elements, %s" % (count, line)


def rune_line(v, _):
    n = v.GetValueAsSigned()
    return "%d %r" % (n, chr(n)) if 0 <= n < 0xD800 or 0xDFFF < n < 0x110000 else str(n)


def chan_line(v, deep):
    found = waiting(v)
    if found is None:
        return NOTHING
    count, room, closed = found
    line = "%d of %d waiting" % (count, room) if room else "no room for values"
    return line + (", closed" if closed else "")


def pointer_line(v, deep):
    if deep >= DEPTH:
        return "..."
    held = v.Dereference()
    if memory(v, v.GetValueAsUnsigned(0), 1) is None:
        return NOTHING
    return words(held, deep + 1)


def shared_line(v, deep):
    return pointer_line(v, deep) if counted(v) else NOTHING


LINES = {
    "string": string_line,
    "slice": slice_line,
    "map": map_line,
    "optional": optional_line,
    "dense": dense_line,
    "choice": choice_line,
    "interface": interface_line,
    "func": func_line,
    "chan": chan_line,
    "pointer": pointer_line,
    "shared": shared_line,
    "array": array_line,
    "rune": rune_line,
}


def summary(v, _):
    """What stands beside the name of a variable."""
    try:
        text = words(v)
        return text.partition(" ")[2] if shape(v.GetType()) == "rune" else text
    except Exception as problem:  # a formatter that fails would hide the variable
        return "(cannot be shown: %s)" % problem


# ---- The parts of a value


class Parts:
    """The elements, the entries or the fields that a value is opened into."""

    def __init__(self, v, _):
        self.v = v
        self.update()

    def update(self):
        self.count, self.one = 0, lambda i: None
        try:
            self.open(self.v, 0)
        except Exception:
            self.count = 0
        return False

    def open(self, v, steps):
        """Finds the parts of a value. What stands for another value has the parts of that one."""
        if steps > 8:
            return
        kind = shape(v.GetType())
        v = plain(v)
        if kind == "slice":
            self.count, self.one = bounded(v) or 0, lambda i: element(v, i)
        elif kind == "map":
            first, places = entries(v) or (None, [])
            self.count, self.one = len(places), lambda i: self.entry(v, first, places[i], i)
        elif kind == "chan":
            found = waiting(v)
            if found:
                self.count, self.one = found[0], lambda i: self.waiting(v, found[1], i)
        elif kind == "optional":
            if address(v, "some") == 1 and part(v, "value").IsValid():
                self.open(part(v, "value"), steps + 1)
        elif kind == "dense":
            if not empty(v):
                self.open(part(v, "value"), steps + 1)
        elif kind in ("choice", "interface"):
            found = alternative(v) if kind == "choice" else concrete(v)
            if found and found[1]:
                self.open(found[1], steps + 1)
        elif kind in ("pointer", "shared"):
            if memory(v, v.GetValueAsUnsigned(0), 1) is not None:
                self.open(v.Dereference(), steps + 1)
        elif kind is None:
            self.count, self.one = v.GetNumChildren(), v.GetChildAtIndex

    def entry(self, v, first, at, i):
        e = entry(v, first, at)
        key = part(e, "key")
        value = part(e, "value")
        if value.GetType().GetByteSize():
            name, shown = "[" + words(key, 1) + "]", value
        else:
            name, shown = "[%d]" % i, key  # a set
        return v.CreateValueFromAddress(name, shown.GetLoadAddress(), shown.GetType())

    def waiting(self, v, room, i):
        record = part(v, "channel").Dereference()
        ring = part(record, "ring")
        kind = ring.GetType().GetPointeeType()
        place = (number(record, "out") + i) % room
        return v.CreateValueFromAddress("[%d]" % i, ring.GetValueAsUnsigned(0) + place * kind.GetByteSize(), kind)

    def num_children(self, most=None):
        return self.count if most is None else min(self.count, most)

    def has_children(self):
        return self.count > 0

    def get_child_at_index(self, i):
        return self.one(i) if 0 <= i < self.count else None

    def get_child_index(self, name):
        for i in range(min(self.count, TEXT)):
            child = self.one(i)
            if child is not None and child.GetName() == name:
                return i
        return -1


def __lldb_init_module(debugger, _):
    # LLDB reads the file once more as soon as it is named as the one that knows the goroutines.
    told = lldb.__dict__.setdefault("toldOfComeback", set())
    if debugger.GetID() in told:
        return
    told.add(debugger.GetID())
    here = os.path.abspath(__file__)
    for command in (
        "type format add -w comeback -f unsigned uint8 byte",
        "type format add -w comeback -f decimal int8",
        "type summary add -w comeback -e -p -F comeback.summary --recognizer-function comeback.known",
        "type summary add -w comeback -F comeback.summary --recognizer-function comeback.referred",
        "type synthetic add -w comeback -l comeback.Parts --recognizer-function comeback.opened",
        "type category enable comeback",
        'settings set target.process.python-os-plugin-path "%s"' % here.replace("\\", "\\\\").replace('"', '\\"'),
        'frame recognizer add -l comeback.Inner -s . -x -n "^(runtime\\\\..*|cb\\\\..*|main|_start|start|__libc_start.*|.*\\\\$(lent|owned|run|free|room))$" -f false',
    ):
        quietly(debugger, command)
    quietly(debugger, 'frame recognizer add -l comeback.Inner -s "^(%s)$" -x -n "." -f false' % SYSTEM)
    askNobody(debugger)
    for setting in ("thread-format", "thread-stop-format"):
        form = lldb.SBDebugger.GetInternalVariableValue(setting, debugger.GetInstanceName())
        if form.GetSize() == 1:
            form = form.GetStringAtIndex(0).strip('"').replace("${thread.name}", "${script.thread:comeback.named}")
            lldb.SBDebugger.SetInternalVariable(setting, form, debugger.GetInstanceName())
    # Every program that LLDB loads from now on has these stops.
    for name in ENDS:
        stop = debugger.GetDummyTarget().BreakpointCreateByName(name)
        stop.AddName("panic")
        stop.SetScriptCallbackFunction("comeback.raised")
    quietly(debugger, "command script add -o -f comeback.goroutines goroutines")
    quietly(debugger, "command script add -o -f comeback.reasons reason")
    quietly(debugger, "target stop-hook add -P comeback.Onward")
    quietly(debugger, 'settings set target.process.thread.step-avoid-regexp "^(std::|runtime\\\\.|cb\\\\.)"')


def quietly(debugger, command):
    """Carries out a command of LLDB. One that this LLDB does not have is left out."""
    debugger.GetCommandInterpreter().HandleCommand(command, lldb.SBCommandReturnObject(), False)


def askNobody(debugger):
    """Keeps LLDB from asking servers for the debug information of the system's libraries, where the environment names
    some, or who built LLDB: a program would wait for seconds or minutes before it starts, every time. Where the person
    has said how long LLDB may wait, it asks them."""
    def setting(name):
        found = lldb.SBDebugger.GetInternalVariableValue("plugin.symbol-locator.debuginfod." + name, debugger.GetInstanceName())
        return [found.GetStringAtIndex(i) for i in range(found.GetSize())]

    if setting("server-urls") and setting("timeout") == ["0"] and not os.environ.get("DEBUGINFOD_TIMEOUT"):
        quietly(debugger, "settings set symbols.enable-external-lookup false")


# ---- Frames

# What cb makes around a function of the program, and the libraries of the system that start every program and in
# which it waits.
# The first frame of a stack is shown: LLDB steps out of a function only where a frame above it is.
FIRST = ("_start", "start", "cb.go.begin")
MADE = re.compile(r"\$(lent|owned|run|free|room)$")
# The name of the part of a function with a large frame that asks whether the stack has room for it, and then calls the
# part with the body.
ASKS = "$room"
SYSTEM = "libc\\\\.so\\\\.6|ld-linux.*|ld-musl.*|libsystem_.*|dyld"


class Inner:
    """The frames of the runtime, of the start of a program and of the system, which no list of calls shows unasked."""

    def __init__(self):
        pass

    def get_recognized_arguments(self, frame):
        return []  # LLDB before version 23 asks for them each time

    def should_hide(self, frame):
        name = frame.GetFunctionName()
        # Where a thread has no frame of the program, LLDB would show the system's library instead of this one.
        return name not in FIRST and (name not in ENDS or written(frame.GetThread(), 0) is not None)

    def get_stop_description(self, frame):
        return why(frame)

    def select_most_relevant_frame(self, frame):
        return written(frame.GetThread(), frame.GetFrameID() + 1) or frame


def why(frame):
    """Returns why the program stops in a frame of the runtime, or nothing where it stands anywhere else."""
    name = frame.GetFunctionName()
    if name == FATAL:
        return FATALS.get(frame.GetThread().GetFrameAtIndex(frame.GetFrameID() + 1).GetFunctionName(), ENDS[FATAL])
    if name != RAISES:
        return ENDS.get(name)
    value = frame.FindVariable("value")
    return "panic: " + reason(value) if value.IsValid() else "panic"


def reasons(debugger, thread, out, __):
    """Says which panic or fatal error the program was stopped at. An editor asks this of a thread by its number."""
    process = debugger.GetSelectedTarget().GetProcess()
    if thread.isdigit():
        process.SetSelectedThreadByID(int(thread))
    stopped = process.GetSelectedThread()
    said = why(stopped.GetFrameAtIndex(0))
    if said:
        out.AppendMessage(said)
    elif stopped.GetStopReason() == lldb.eStopReasonBreakpoint and stopped.GetStopReasonDataAtIndex(0) in Onward.stops:
        out.AppendMessage("step")


# Where `cb debug` lays out the sources of the packages that come with cb. Without it their paths begin with `cb:`.
HELD = os.path.join(os.path.dirname(os.path.abspath(__file__)), "cb") + os.sep


def inner(frame):
    """Says whether a frame is one of the runtime, or of what cb makes around a function of the program."""
    name = frame.GetFunctionName() or ""
    return name.startswith(("runtime.", "cb.")) or name in FIRST + ("main",) or MADE.search(name) is not None


def stepped(thread):
    """Says whether a thread stops at the end of a step, other than one over a single instruction."""
    if thread.GetStopReason() != lldb.eStopReasonPlanComplete:
        return False
    return not (thread.GetStopDescription(40) or "").startswith("instruction")


class Onward:
    """Goes on where a step ends in the runtime, as one past the end of `main` or of a goroutine's function does: to the
    function of the program that called, and where there is none to whatever comes next. Who stands in the runtime already
    steps there as anywhere else."""

    stops = set()  # the numbers of the breakpoints that end such a step

    def __init__(self, _, __, ___):
        self.target, self.within = None, False

    def handle_stop(self, context, out):
        # The hook is made once, for a target that has no program yet, and LLDB copies it to the others.
        self.target, thread = context.GetTarget(), context.GetThread()
        frame = thread.GetFrameAtIndex(0)
        within, self.within = self.within, inner(frame)
        if (frame.GetFunctionName() or "").endswith(ASKS) and self.enters(thread, frame):
            return False
        if thread.GetStopReason() == lldb.eStopReasonBreakpoint:
            self.say(thread, out)
        if within or not self.within or not stepped(thread):
            return True
        self.within = False
        back = written(thread, 1)
        if back is not None:
            self.stopAt(thread, back.GetPCAddress())
        return False

    def stopAt(self, thread, address):
        """Has a step of a thread end at an address."""
        stop = self.target.BreakpointCreateBySBAddress(address)
        stop.SetThreadID(thread.GetThreadID())
        stop.SetOneShot(True)
        Onward.stops.add(stop.GetID())

    def enters(self, thread, frame):
        """Says whether the program goes on into a function with a large frame from the part of it that asks for the
        room: a step then ends there, and a breakpoint by the name of the function has its other place there. One that
        stops once alone is gone after that, so the program stops for it in the other part."""
        if thread.GetStopReason() == lldb.eStopReasonBreakpoint:
            asked = self.target.FindBreakpointByID(thread.GetStopReasonDataAtIndex(0))
            if asked.IsValid() and not asked.IsOneShot():
                return True
        elif not stepped(thread):
            return False
        for instruction in frame.GetFunction().GetInstructions(self.target):
            if instruction.GetAddress().GetLoadAddress(self.target) < frame.GetPC():
                continue
            name = instruction.GetMnemonic(self.target)
            if name.startswith("ret"):
                return False  # the call is behind it
            if name.startswith(("call", "bl")):
                break
        name = frame.GetFunctionName()[: -len(ASKS)]
        for found in self.target.FindFunctions(name, lldb.eFunctionNameTypeFull):
            function = found.GetFunction()
            if function.IsValid() and function.GetName() == name:
                address = function.GetStartAddress()
                address.OffsetAddress(function.GetPrologueByteSize())
                self.within = False
                self.stopAt(thread, address)
                return True
        return False

    def say(self, thread, out):
        """Says why the program stops, and shows the frame of the program, where LLDB, before version 23, does not ask for
        either."""
        said = why(thread.GetFrameAtIndex(0))
        if said and thread.GetStopDescription(40).startswith("breakpoint"):
            out.Print(said + "\n")
            shown = written(thread, 1)
            if shown is not None:
                thread.SetSelectedFrame(shown.GetFrameID())


def written(thread, start):
    """Returns the nearest frame of a function that the program itself has, from the frame with a number on, and where
    there is none the nearest of a package that comes with cb."""
    nearest = None
    for i in range(start, thread.GetNumFrames()):
        frame = thread.GetFrameAtIndex(i)
        entry = frame.GetLineEntry()
        if (frame.GetFunctionName() or "").startswith(("runtime.", "cb.")) or not entry.IsValid() or entry.GetLine() == 0:
            continue
        path = str(entry.GetFileSpec())
        if "cb:" not in path and not path.startswith(HELD):
            return frame
        nearest = nearest or frame
    return nearest


# The function that every panic goes through before it leaves a frame, and those that a program which cannot go on
# calls where its goroutines still stand as they stood.
RAISES = "runtime.raise"
FATAL = "runtime.fatalStorage"
ENDS = {
    RAISES: "panic",
    FATAL: "fatal error: the program reports it when it goes on",
    "runtime.stopped": "fatal error: a panic came where none can go on, as the program reports when it goes on",
    "runtime.allAsleep": "fatal error: every goroutine is asleep (`goroutines` lists them)",
}

# What the fatal errors are that a program meets now and then, by the function that reports each.
FATALS = {
    "runtime.overflowed": "fatal error: stack overflow",
    "runtime.exhausted": "fatal error: out of memory",
    "runtime.noStack": "fatal error: there is no room for the stack of another goroutine",
}


def reason(value):
    """Says of the value of a panic what the report of the program says: a text, or a value of the runtime in its
    words. The method `Error` of the program is not called, so a value of its own is shown as it is."""
    found = concrete(plain(value))
    if found is None:
        return NOTHING
    name, held = found
    if name == "string" and held:
        return (content(plain(held)) or b"").decode("utf-8", "replace")
    if name in FAILED:
        return "runtime error: " + FAILED[name](lambda part: part_of(held, part))
    return words(value)


def part_of(held, name):
    """Returns a number, a truth value or a text that an error of the runtime holds."""
    v = held.GetChildMemberWithName(name)
    if shape(v.GetType()) == "string":
        return (content(plain(v)) or b"").decode("utf-8", "replace")
    return v.GetValueAsSigned()


def count(has, name):
    """Returns a number that is meant as one without a sign where `above` is set."""
    return has(name) % (1 << 64) if has("above") else has(name)


def bounds(has):
    """An index, or a bound of a slice: see the checks in runtime/error.cb."""
    x, y = count(has, "x"), has("y")
    if has("check") == 2:
        return "slice bounds out of range [:%d] with length %d" % (x, y)
    if has("check") == 3:
        return "slice bounds out of range [%d:%d]" % (x, y)
    return "index out of range [%d] with length %d" % (x, y)


def made(has):
    """A length or a capacity for `make`."""
    if has("check") == 6:
        return "make: length %d out of range" % count(has, "length")
    if has("above") or has("check") == 12:
        return "make: capacity %d out of range" % count(has, "capacity")
    return "make: capacity %d is less than the length %d" % (has("capacity"), has("length"))


def compared(has):
    if has("key"):
        return "a value of the type %s, which cannot be compared, is used as the key of a map" % has("name")
    return "comparing two values of the type %s, which cannot be compared" % has("name")


def locked(has):
    return {
        "Once": "the function that a Once calls has called that Once again",
        "Lazy": "the function that makes the value of a Lazy has asked for that value",
    }.get(has("name"), "this goroutine holds the %s already" % has("name"))


RANGES = (
    "range function continued iteration after function for loop body returned false",
    "range function continued iteration after loop body panic",
    "range function recovered a loop body panic and did not resume panicking",
)

# The errors of the runtime, and what the method `Error` of each says.
FAILED = {
    "runtime.boundsError": bounds,
    "runtime.makeError": made,
    "runtime.compareError": compared,
    "runtime.lockError": locked,
    "runtime.divideError": lambda _: "integer divide by zero",
    "runtime.shiftError": lambda _: "negative shift amount",
    "runtime.rangeError": lambda has: RANGES[has("how")],
    "runtime.channelError": lambda has: "close of closed channel" if has("twice") else "send on closed channel",
    "runtime.tallyError": lambda _: "a WaitGroup was counted down more often than up",
    "runtime.pinError": lambda _: "Unpin was called for a goroutine that is not pinned by Pin",
}


def raised(frame, _, __):
    """Stops where a panic is raised. LLDB keeps what it knows of a frame while the next stop is in the same place, and
    with it what the panic before this one has said, until it is told that the way to know a frame has changed."""
    debugger = frame.GetThread().GetProcess().GetTarget().GetDebugger()
    answer = lldb.SBCommandReturnObject()
    debugger.GetCommandInterpreter().HandleCommand("frame recognizer list", answer, False)
    for line in (answer.GetOutput() or "").splitlines():
        number, _, rest = line.partition(":")
        if rest.startswith(" comeback.Inner") and number.isdigit():
            quietly(debugger, "frame recognizer disable " + number)
            quietly(debugger, "frame recognizer enable " + number)
    return True


# ---- Goroutines

# What the record of a goroutine says of it: the constants of the package `runtime`.
ENDED, FRESH, WAITING, STILL, WAITS = 0, 1, 4, 5, 6
STORAGE = "cb.go.storage"  # the symbol of the storage of the scheduler, and the name of its type
RESTING = (FRESH, WAITING, STILL, WAITS)
REASONS = (
    "waits to send",
    "waits to receive",
    "waits in a select",
    "waits for ever, in a select that has no case to take",
    "waits to lock a sync.Mutex",
    "waits to read what a sync.RWMutex holds",
    "waits to lock a sync.RWMutex",
    "waits for a sync.WaitGroup",
    "waits until the function has returned that a sync.Once calls",
    "waits for the value of a sync.Lazy, which another goroutine makes",
    "waits for the other goroutines of a sync.Each",
)

# Where a switch leaves the registers of a goroutine on its stack, in bytes from the stack pointer, and how
# far the stack pointer goes up when it comes back: see internal/rtir/goroutine.go.
SAVED = {
    "x86_64": (["r15", "r14", "r13", "r12", "rbx", "rbp", "rip"], "rsp", 56),
    "arm64": (["x%d" % i for i in range(19, 29)] + ["fp", "pc"], "sp", 160),
}

# The name of the stack pointer where the server tells of a thread.
SP = {"x86_64": "7", "arm64": "31"}


def unpack(data):
    return int.from_bytes(data, "little")


class Goroutine:
    """A goroutine, as its record has it. Where a thread runs it now, `core` is the place of that thread in the
    list of threads."""

    def __init__(self, number, state, reason, core, registers):
        self.number, self.state, self.reason, self.core, self.registers = number, state, reason, core, registers

    def doing(self):
        if self.core is not None:
            return "runs"
        if self.state == WAITS and self.reason < len(REASONS):
            return REASONS[self.reason]
        return {FRESH: "has not begun", WAITING: "waits for its turn", STILL: "stands still"}.get(self.state, "runs")


class Goroutines:
    """The goroutines of a program: each stack that was ever handed out has a record at its top."""

    def __init__(self, process, arch):
        self.process, self.arch, self.found, self.cut = process, arch, None, False

    def find(self):
        """Looks up once where the records are, and what is where in them."""
        if self.found is None:
            target = self.process.GetTarget()
            kind, symbols = target.FindFirstType(STORAGE), target.FindSymbols(STORAGE)
            storage = symbols.GetContextAtIndex(0).GetSymbol().GetStartAddress() if len(symbols) > 0 else None
            if not kind.IsValid() or storage is None or storage.GetLoadAddress(target) == lldb.LLDB_INVALID_ADDRESS:
                return None
            at = {kind.GetFieldAtIndex(i).GetName(): kind.GetFieldAtIndex(i) for i in range(kind.GetNumberOfFields())}
            stack = at["stack"].GetType().GetPointeeType()
            record = stack.GetFieldAtIndex(0)
            inner = record.GetType()
            places = {inner.GetFieldAtIndex(i).GetName(): inner.GetFieldAtIndex(i).GetOffsetInBytes() for i in range(inner.GetNumberOfFields())}
            fields = [at[name].GetOffsetInBytes() for name in ("stack", "used", "main")]
            self.found = (storage.GetLoadAddress(target), fields, stack.GetByteSize(), record.GetOffsetInBytes(), places)
        return self.found

    # LLDB asks for the registers of a thread also where it lets nobody read memory any more, just before the
    # program goes on. So they are read here, with the list. Each read is a question to the server that holds the
    # program and takes as long as any other: one that brings both the record and what lies below it on the stack
    # has the registers of nearly every goroutine too.

    def kept(self, data, places, below, at):
        """Returns the registers of a goroutine that a switch has left on its stack. `below` is what lies on the
        stack below the record, which lies at `at`."""
        names, _, up = SAVED[self.arch]
        sp, size = unpack(data[places["sp"]:places["sp"] + 8]), 8 * len(names)
        start = sp - (at - len(below))
        kept = below[start:start + size] if 0 <= start <= len(below) - size else self.read(sp, size)
        return None if kept is None else kept + (sp + up).to_bytes(8, "little")

    def fresh(self, data, places, at):
        """Returns registers that say where a goroutine is about to begin."""
        names, _, _ = SAVED[self.arch]
        return bytes(8 * (len(names) - 1)) + data[places["run"]:places["run"] + 8] + at.to_bytes(8, "little")

    def read(self, at, size):
        problem = lldb.SBError()
        data = self.process.ReadMemory(at, size, problem)
        return data if problem.Success() else None

    def pointers(self):
        """Returns the stack pointer of each thread of the system. While a plug in makes the list of threads, LLDB
        has none to ask, so the server that holds the program is asked."""
        answer = lldb.SBCommandReturnObject()
        commands = self.process.GetTarget().GetDebugger().GetCommandInterpreter()
        # Without a context of its own the command looks at the chosen thread, whose registers LLDB would then
        # keep from before it knows which thread of the system runs it now.
        alone = lldb.SBExecutionContext(self.process)
        commands.HandleCommand("process plugin packet send jThreadsInfo", alone, answer, False)
        said = answer.GetOutput() or ""
        try:
            threads = json.loads(said[said.index("response:") + len("response:"):])
            return [unpack(bytes.fromhex(t["registers"][SP[self.arch]])) for t in threads]
        except (ValueError, KeyError, TypeError):
            return []

    def every(self):
        """Returns the goroutines that have not ended."""
        found = self.find()
        if found is None:
            return []
        storage, fields, size, record_at, places = found
        region, used, main = (unpack(self.read(storage + at, 8) or b"") for at in fields)
        if region == 0:
            return []
        cores = {}
        for core, sp in enumerate(self.pointers()):
            if region <= sp < region + used * size:
                cores[region + (sp - region) // size * size + record_at] = core
            elif main - record_at <= sp < main:
                cores[main] = core
        records = {region + i * size + record_at for i in range(min(used, MANY))} | set(cores)
        if main:  # its stack does not lie with the others
            records.add(main)
        out, self.cut = [], used > MANY
        for at in records:
            around = self.read(at - BELOW, BELOW + RECORD)
            if around is None:
                continue
            below, data = around[:BELOW], around[BELOW:]
            state = unpack(data[places["state"]:places["state"] + 4])
            if state == ENDED or state not in RESTING and at not in cores:
                continue
            number = unpack(data[places["number"]:places["number"] + 8])
            if number == 0:
                continue  # a thread of the runtime that runs no goroutine now
            reason = unpack(data[places["waitsTo"]:places["waitsTo"] + 4])
            registers = None
            if at not in cores:
                registers = self.fresh(data, places, at) if state == FRESH else self.kept(data, places, below, at)
            out.append(Goroutine(number, state, reason, cores.get(at), registers))
        return sorted(out, key=lambda g: g.number)


class OperatingSystemPlugIn:
    """Shows each goroutine as a thread of the program, so that the list of threads, `bt` and every editor know
    them, and so that a step follows its goroutine from one thread of the system to another. LLDB asks for it by
    this name."""

    def __init__(self, process):
        arch = process.GetTarget().GetTriple().split("-")[0]
        self.arch = "arm64" if arch == "aarch64" else arch
        self.all, self.known, self.info = Goroutines(process, self.arch), {}, None
        lldb.__dict__.setdefault("goroutinesOfComeback", {})[process.GetUniqueID()] = self

    def create_thread(self, tid, context):
        return None

    def does_plugin_report_all_threads(self):
        return not self.all.cut

    def get_thread_info(self):
        self.known = {}
        if self.arch not in SAVED:
            return []
        out = []
        for g in self.all.every():
            tid = 0x100000000 + g.number
            self.known[tid] = g
            # LLDB keeps the first name that it is given for a thread: what the goroutine does is said by `named`.
            one = {"tid": tid, "name": "goroutine %d" % g.number, "state": "stopped", "stop_reason": "none"}
            if g.core is not None:
                one["core"] = g.core
            out.append(one)
        return out

    def get_register_info(self):
        if self.info is None:
            names, sp, _ = SAVED[self.arch]
            registers = []
            for i, name in enumerate(names + [sp]):
                one = {"name": name, "bitsize": 64, "offset": 8 * i, "encoding": "uint", "format": "hex", "set": 0}
                one.update(NUMBERS[self.arch].get(name, {}))
                registers.append(one)
            self.info = {"sets": ["General Purpose Registers"], "registers": registers}
        return self.info

    def get_register_data(self, tid):
        g = self.known.get(tid)
        return None if g is None else g.registers


def named(thread, _):
    """Returns the name of a thread in a list: a goroutine with what it does now."""
    plug = lldb.__dict__.get("goroutinesOfComeback", {}).get(thread.GetProcess().GetUniqueID())
    g = plug.known.get(thread.GetThreadID()) if plug else None
    if g:
        return "goroutine %d, %s" % (g.number, g.doing())
    # A program that never writes `go` has no goroutines at all, and one thread with the name of the program.
    return "a thread without a goroutine" if plug and plug.known else thread.GetName() or ""


def goroutines(debugger, number, out, __):
    """Lists the goroutines: what each does, and where in the program it is. With a number, as in `goroutines 4`, that goroutine is chosen: `bt`, `up` and `v` are about it then."""
    process = debugger.GetSelectedTarget().GetProcess()
    if process.GetState() != lldb.eStateStopped:
        out.SetError("the program does not run, or is not stopped")
        return
    plug = lldb.__dict__.get("goroutinesOfComeback", {}).get(process.GetUniqueID())
    if number.strip():
        choose(process, plug, number.strip(), out)
        return
    lines = []
    for thread in process:
        if plug and thread.GetThreadID() in plug.known:
            frame, mark = written(thread, 0), "*" if thread == process.GetSelectedThread() else " "
            entry = frame.GetLineEntry() if frame else None
            where = "%s:%d in %s" % (entry.GetFileSpec().GetFilename(), entry.GetLine(), frame.GetFunctionName()) if frame else ""
            lines.append(("%s thread #%d" % (mark, thread.GetIndexID()), named(thread, None), where))
    wide = [max([len(line[i]) for line in lines] or [0]) for i in (0, 1)]
    for first, name, where in lines:
        out.AppendMessage(("%-*s  %-*s  %s" % (wide[0], first, wide[1], name, where)).rstrip())
    if not lines:
        out.AppendMessage("the program has started no goroutine yet")
    elif plug.all.cut:
        out.AppendMessage("(the first %d, and those that run)" % MANY)


def choose(process, plug, number, out):
    """Chooses a goroutine, and in it the nearest frame of the program."""
    for thread in process:
        g = plug.known.get(thread.GetThreadID()) if plug else None
        if g and str(g.number) == number:
            process.SetSelectedThread(thread)
            frame = written(thread, 0)
            if frame:
                thread.SetSelectedFrame(frame.GetFrameID())
            return
    out.SetError("no goroutine has the number %s: `goroutines` lists them" % number)


def numbers(names, generic):
    """Returns the numbers that the unwind tables have for registers."""
    out = {}
    for name, number in names:
        out[name] = {"gcc": number, "dwarf": number}
        if name in generic:
            out[name]["generic"] = generic[name]
    return out


NUMBERS = {
    "x86_64": numbers([("rbx", 3), ("rbp", 6), ("rsp", 7), ("r12", 12), ("r13", 13), ("r14", 14), ("r15", 15), ("rip", 16)],
                      {"rip": "pc", "rsp": "sp", "rbp": "fp"}),
    "arm64": numbers([("x%d" % i, i) for i in range(19, 29)] + [("fp", 29), ("sp", 31), ("pc", 32)],
                     {"pc": "pc", "sp": "sp", "fp": "fp"}),
}
