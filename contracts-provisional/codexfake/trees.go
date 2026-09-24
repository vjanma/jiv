// Pure-Go git tree encoding for the vendor double. The fake must materialize
// the same bytes real git would: the digests it reports and the objects it
// serves are cross-checked against `git write-tree`/`git hash-object` in the
// contract tests, so the encoding here has to be exact.
package codexfake

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
)

// gitTree builds the tree objects for a file manifest and returns the root
// digest (git-tree-sha1 hex) plus every object emitted (blobs, subtrees,
// root), keyed by hex digest, each as a complete loose-object stream —
// "<type> <size>\0" followed by the body — so sha1(stream) == key.
func gitTree(files []TreeFile) (string, map[string][]byte, error) {
	root := &dirNode{files: map[string]TreeFile{}, dirs: map[string]*dirNode{}}
	seen := map[string]bool{}
	for _, f := range files {
		if err := validFixturePath(f.Path); err != nil {
			return "", nil, err
		}
		if seen[f.Path] {
			return "", nil, fmt.Errorf("duplicate manifest path %q", f.Path)
		}
		seen[f.Path] = true
		parts := strings.Split(f.Path, "/")
		n := root
		for _, p := range parts[:len(parts)-1] {
			next, ok := n.dirs[p]
			if !ok {
				next = &dirNode{files: map[string]TreeFile{}, dirs: map[string]*dirNode{}}
				n.dirs[p] = next
			}
			n = next
		}
		leaf := parts[len(parts)-1]
		if _, isFile := n.files[leaf]; isFile {
			return "", nil, fmt.Errorf("path %q is both a file and a directory", f.Path)
		}
		if _, isDir := n.dirs[leaf]; isDir {
			return "", nil, fmt.Errorf("path %q is both a file and a directory", f.Path)
		}
		n.files[leaf] = f
	}

	objects := map[string][]byte{}
	d, err := root.write(objects)
	if err != nil {
		return "", nil, err
	}
	return d, objects, nil
}

type dirNode struct {
	files map[string]TreeFile
	dirs  map[string]*dirNode
}

func (n *dirNode) write(objects map[string][]byte) (string, error) {
	type entry struct {
		mode string
		name string
		sha  [20]byte
	}
	var entries []entry

	for name, f := range n.files {
		mode := f.Mode
		if mode == "" {
			mode = "100644"
		}
		stream := gitObject("blob", []byte(f.Content))
		h := sha1.Sum(stream)
		objects[hex.EncodeToString(h[:])] = stream
		entries = append(entries, entry{mode: mode, name: name, sha: h})
	}
	for name, d := range n.dirs {
		sub, err := d.write(objects)
		if err != nil {
			return "", err
		}
		raw, err := hex.DecodeString(sub)
		if err != nil {
			return "", err
		}
		var sha [20]byte
		copy(sha[:], raw)
		entries = append(entries, entry{mode: "40000", name: name, sha: sha})
	}

	// Git sorts tree entries by raw name bytes, comparing directory names as
	// if suffixed with "/".
	sort.Slice(entries, func(i, j int) bool {
		ni, nj := entries[i].name, entries[j].name
		if entries[i].mode == "40000" {
			ni += "/"
		}
		if entries[j].mode == "40000" {
			nj += "/"
		}
		return ni < nj
	})

	var body []byte
	for _, e := range entries {
		body = append(body, []byte(e.mode+" "+e.name+"\x00")...)
		body = append(body, e.sha[:]...)
	}
	stream := gitObject("tree", body)
	h := sha1.Sum(stream)
	objects[hex.EncodeToString(h[:])] = stream
	return hex.EncodeToString(h[:]), nil
}

func gitObject(typ string, body []byte) []byte {
	hdr := fmt.Sprintf("%s %d\x00", typ, len(body))
	out := make([]byte, 0, len(hdr)+len(body))
	out = append(out, hdr...)
	return append(out, body...)
}

func validFixturePath(p string) error {
	if p == "" {
		return fmt.Errorf("empty manifest path")
	}
	if strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return fmt.Errorf("manifest path %q must be relative without trailing slash", p)
	}
	for _, seg := range strings.Split(p, "/") {
		switch seg {
		case "", ".", "..", "\x00":
			return fmt.Errorf("manifest path %q has an invalid segment", p)
		}
	}
	return nil
}
