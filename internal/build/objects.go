package build

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/sha256"
	"github.com/comeback-lang/comeback/internal/toolchain"
	"github.com/comeback-lang/comeback/internal/version"
)

// CacheVariable is the environment variable that names the directory in which cb keeps
// the object files clang made, or that turns this off with the value `off`.
const CacheVariable = "CB_CACHE"

// maxObjects is the size, in bytes, that the kept object files may have together.
const maxObjects = 1 << 30

// objectForm starts every kept object file, before the digest of the object. It changes
// when the form of the file or what goes into its key changes.
const objectForm = "cb object 2 "

// objects is where the object files are kept that clang made of LLVM IR, so that a build
// that arrives at the same IR again need not run clang on it. Nothing else is kept: cb
// checks the whole program on every build, and links it on every build.
//
// A file that is missing, damaged or cannot be written costs time and nothing else, so
// no operation here reports an error. The zero value keeps nothing and finds nothing.
type objects struct {
	dir string // empty when nothing is kept
}

// keptObjects returns the place that the environment names, or the one in the user's
// cache directory. The object files there become part of programs, so a directory in
// which someone else can write is not used.
func keptObjects() (objects, []diag.Diagnostic) {
	dir, _ := host.Getenv(CacheVariable)
	switch {
	case dir == "off":
		return objects{}, []diag.Diagnostic{}
	case dir == "":
		user, found := host.CacheDir()
		if !found {
			return objects{}, []diag.Diagnostic{}
		}
		dir = filepath.Join(user, "comeback")
	case !filepath.IsAbs(dir):
		return objects{}, []diag.Diagnostic{{
			Code:      diag.FileError,
			Message:   CacheVariable + " does not say where to keep object files",
			Unlocated: true,
			Notes: []string{
				CacheVariable + " is set to `" + dir + "`, which is neither `off` nor the full path of a directory",
				"cb keeps the object files that clang makes, to use them again when the code has not changed; a path that starts from the current directory would name another place in every directory",
			},
			Help: []string{"set " + CacheVariable + " to a full path, or to `off` to keep nothing, or unset it to use your cache directory"},
		}}
	}
	dir = filepath.Join(dir, "objects")
	if !host.PrivateDir(dir) {
		return objects{}, []diag.Diagnostic{}
	}
	return objects{dir: dir}, []diag.Diagnostic{}
}

// objectKey returns the name under which the object file is kept that clang makes of an
// IR with the given arguments, the names of files left out of them. It is a digest of
// what the object depends on. The second result is false when that is not known.
func objectKey(clang toolchain.Clang, args []string, ir string) (string, bool) {
	identity, known := clang.Identity(args, "ir")
	if !known {
		return "", false
	}
	return sha256.Sum(objectText("", identity, args, ir)), true
}

// objectText returns what an object depends on, as one text: what it is made of, which is empty for
// LLVM IR, the clang that makes it, its arguments, and the text that it is given.
func objectText(kind string, identity string, args []string, text string) string {
	var b strings.Builder
	b.WriteString(objectForm + kind + strconv.Quote(version.Version) + "\n" + identity)
	for _, arg := range args {
		b.WriteString(strconv.Quote(arg) + "\n")
	}
	// An empty line ends the arguments, so nothing can pass from them into the text.
	b.WriteString("\n" + text)
	return b.String()
}

// sealed returns what a kept file holds: a line that says the form of the file and a
// digest of the key and the object, and then the object.
func sealed(key string, object string) string {
	return objectForm + sha256.Sum(key+"\n"+object) + "\n" + object
}

// packed returns what is kept of a run of clang: the length of what it reports of the
// frames, that report, and the object file. unpacked takes it apart again.
func packed(frames string, object string) string {
	return strconv.Itoa(len(frames)) + "\n" + frames + object
}

func unpacked(whole string) (string, string) {
	number, rest, _ := strings.Cut(whole, "\n")
	length, err := strconv.Atoi(number)
	if err != nil || length < 0 || length > len(rest) {
		length = 0
	}
	return rest[:length], rest[length:]
}

// find returns the object file kept under a key. A file that is not what was written
// under that key is no object, and is written again by the build that finds it.
func (o objects) find(key string) (string, bool) {
	if o.dir == "" {
		return "", false
	}
	text, err := host.ReadRegular(filepath.Join(o.dir, key+".o"), maxObjects)
	if err != nil {
		return "", false
	}
	_, object, _ := strings.Cut(text, "\n")
	if text != sealed(key, object) {
		return "", false
	}
	return object, true
}

// keep stores an object file under a key, and makes room when the files together are
// larger than most.
func (o objects) keep(key string, object string, most int64) {
	if o.dir == "" {
		return
	}
	if err := host.ReplaceFile(o.dir, key+".o", sealed(key, object)); err != nil {
		return
	}
	o.makeRoom(most)
}

// makeRoom removes the oldest files until the rest take three quarters of most, when all
// of them take more than most. A file that a stopped build left unfinished counts and
// goes like any other. A file that cb did not write is left alone.
func (o objects) makeRoom(most int64) {
	found, err := host.ListFiles(o.dir)
	if err != nil {
		return
	}
	files, total := []host.File{}, int64(0)
	for _, f := range found {
		if isKept(f.Name) {
			files = append(files, f)
			total += f.Size
		}
	}
	if total <= most {
		return
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Changed < files[j].Changed })
	for _, f := range files {
		if total <= most/4*3 {
			return
		}
		if err := host.RemoveAll(filepath.Join(o.dir, f.Name)); err == nil {
			total -= f.Size
		}
	}
}

// isKept reports whether a name is one that cb gives to a file it keeps: a key with the
// extension of an object, or a file that is not finished.
func isKept(name string) bool {
	if number, unfinished := strings.CutPrefix(name, host.TemporaryPrefix); unfinished {
		return strings.Trim(number, "0123456789") == ""
	}
	key, object := strings.CutSuffix(name, ".o")
	return object && len(key) == 64 && strings.Trim(key, "0123456789abcdef") == ""
}
