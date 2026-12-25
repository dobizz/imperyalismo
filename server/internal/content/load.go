package content

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

// MaxFileSize is the largest content file that Load accepts, in bytes. It matches the limit that
// the repository's commit hook puts on any file.
const MaxFileSize = 1 << 20

const maxKeyLength = 64

var (
	keyPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	// Lowercase names mean the same on file systems that ignore case and those that do not.
	dirPattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	filePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*\.yaml$`)
)

// Load reads all content from fsys, whose root is the content directory. If anything is wrong with
// the files it returns an [*Error] that lists every problem, and no set.
//
// Symbolic links are rejected. To also have the operating system prevent access outside the
// directory, pass the file system of an [os.Root].
func Load(fsys fs.FS) (*Set, error) {
	set := &Set{}
	l := &loader{fsys: fsys, tables: map[Kind]table{}, keys: map[Kind]map[string]position{}, unread: map[Kind]bool{}}
	for _, k := range set.kinds() {
		l.tables[k.kind] = k.table
		l.keys[k.kind] = map[string]position{}
	}
	if err := fs.WalkDir(fsys, ".", l.visit); err != nil {
		return nil, fmt.Errorf("read content directory: %w", err)
	}
	l.resolve()
	if len(l.problems) > 0 {
		return nil, newError(l.problems)
	}
	for _, k := range set.kinds() {
		k.table.sort()
	}
	l.checkNations(set)
	l.checkEconomy(set)
	l.checkDeposits(set)
	l.checkRivers(set)
	l.checkUnits(set)
	l.checkEvents(set)
	l.checkTechs(set)
	if len(l.problems) > 0 {
		return nil, newError(l.problems)
	}
	set.Hash = hashSet(set)
	return set, nil
}

type position struct {
	file string
	line int
}

// use is one place where an entry refers to another.
type use struct {
	position
	field string
	kind  Kind
	key   string
}

type loader struct {
	fsys     fs.FS
	tables   map[Kind]table
	keys     map[Kind]map[string]position // where each key was first defined
	unread   map[Kind]bool                // kinds with entries that could not be read
	uses     []use
	problems []Problem
}

func (l *loader) report(at position, format string, args ...any) {
	l.problems = append(l.problems, Problem{File: at.file, Line: at.line, Message: fmt.Sprintf(format, args...)})
}

// visit handles one file or directory. It returns an error only if the root cannot be read.
func (l *loader) visit(name string, d fs.DirEntry, err error) error {
	at := position{file: name}
	top, _, nested := strings.Cut(name, "/")
	kind := Kind(top)
	for _, inMap := range []Kind{KindDeposits, KindRivers} {
		if name == string(inMap) || strings.HasPrefix(name, string(inMap)+"/") {
			kind = inMap
		}
	}
	if err != nil {
		if name == "." {
			return err
		}
		l.unread[kind] = true
		l.report(at, "cannot read directory: %v", err)
		return nil
	}
	if name == "." {
		return nil
	}
	_, known := l.tables[kind]
	switch base := d.Name(); {
	case d.Type()&fs.ModeSymlink != 0:
		l.unread[kind] = true
		l.report(at, "symbolic links are not allowed")
	case d.IsDir() && !nested && !known:
		l.report(at, "unknown content directory")
		return fs.SkipDir
	case d.IsDir() && !dirPattern.MatchString(base):
		l.unread[kind] = true
		l.report(at, "directory names may use only a-z, 0-9, _ and -")
		return fs.SkipDir
	case d.IsDir():
		// Its files are visited next.
	case base == "README.md", strings.HasPrefix(base, ".") && !isYAML(base):
		// Documentation, .gitkeep, and files that operating systems and editors leave behind.
	case !d.Type().IsRegular():
		l.report(at, "not a regular file")
	case !filePattern.MatchString(base):
		l.unread[kind] = true
		l.report(at, "unexpected file: data file names use a-z, 0-9, _ and -, and end in .yaml")
	case !nested:
		l.report(at, "data files belong in the directory of their kind")
	default:
		if !l.loadFile(name, kind) {
			l.unread[kind] = true
		}
	}
	return nil
}

func isYAML(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".yaml" || ext == ".yml"
}

// loadFile reads one file. It returns false if some of the file's entries could not be identified.
func (l *loader) loadFile(name string, kind Kind) bool {
	at := position{file: name}
	data, err := readFile(l.fsys, name)
	if err != nil {
		l.report(at, "%v", err)
		return false
	}
	root, line, err := parse(data)
	if err != nil {
		l.report(position{name, line}, "%v", err)
		return false
	}
	if root.Kind != yaml.SequenceNode {
		l.report(position{name, root.Line}, "must be a list of entries, not %s", describe(root))
		return false
	}
	d := &decoder{loader: l, file: name}
	if !d.plain(root, "") {
		return false
	}
	ok := true
	for _, node := range root.Content {
		ok = l.loadEntry(d, node, kind) && ok
	}
	return ok
}

// loadEntry reads one entry. It returns false if the entry's key could not be read.
func (l *loader) loadEntry(d *decoder, node *yaml.Node, kind Kind) bool {
	t := l.tables[kind]
	entry := reflect.New(t.entryType()).Elem()
	d.decode(node, entry, "")

	key := entry.Interface().(keyed).contentKey()
	if key == "" {
		return false // already reported as missing or malformed
	}
	at := position{d.file, node.Line}
	if len(key) > maxKeyLength || !keyPattern.MatchString(key) {
		l.report(at, "bad key %q: use lowercase words joined by _, starting with a letter, at most %d characters",
			key, maxKeyLength)
	}
	if first, taken := l.keys[kind][key]; taken {
		l.report(at, "duplicate key %q in %s, first defined at %s:%d", key, kind, first.file, first.line)
		return true
	}
	l.keys[kind][key] = at
	t.add(entry)
	return true
}

// resolve checks every reference. If some entries of a kind could not be read, a missing key proves
// nothing, so it reports only the cause and not each reference to them.
func (l *loader) resolve() {
	for _, u := range l.uses {
		if _, ok := l.keys[u.kind][u.key]; !ok && !l.unread[u.kind] {
			l.report(u.position, "%s: no entry %q in %s", u.field, u.key, u.kind)
		}
	}
}

func readFile(fsys fs.FS, name string) (data []byte, err error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, fmt.Errorf("cannot open: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	// Read one byte past the limit instead of trusting the size the file system reports.
	data, err = io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read: %w", err)
	}
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("file is larger than %d bytes", MaxFileSize)
	}
	return data, nil
}

// parse returns the root node of the only document in data, or an error and its line if known.
func parse(data []byte) (root *yaml.Node, line int, err error) {
	if !utf8.Valid(data) {
		return nil, 0, errors.New("file is not valid UTF-8")
	}
	dec, err := yaml.NewLoader(bytes.NewReader(data))
	if err != nil {
		return nil, 0, fmt.Errorf("start YAML parser: %w", err)
	}
	var doc, extra yaml.Node
	err = dec.Load(&doc)
	if errors.Is(err, io.EOF) || err == nil && isEmpty(doc.Content[0]) {
		return nil, 0, errors.New("file has no entries")
	}
	if err != nil {
		return nil, errorLine(err), fmt.Errorf("invalid YAML: %w", err)
	}
	switch err := dec.Load(&extra); {
	case errors.Is(err, io.EOF):
		return doc.Content[0], 0, nil
	case err != nil:
		return nil, errorLine(err), fmt.Errorf("invalid YAML: %w", err)
	}
	return nil, extra.Line, errors.New("a file must hold one YAML document, but another starts here")
}

func isEmpty(n *yaml.Node) bool {
	return n.ShortTag() == "!!null" || n.Kind == yaml.SequenceNode && len(n.Content) == 0
}

func errorLine(err error) int {
	if e, ok := errors.AsType[*yaml.LoadError](err); ok {
		return e.Mark.Line
	}
	return 0
}
