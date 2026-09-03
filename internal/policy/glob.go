package policy

import (
	"regexp"
	"strings"
	"sync"
)

var (
	globMu    sync.Mutex
	globCache = map[string]*regexp.Regexp{}
)

// Match reports whether path matches a policy glob. `**` matches across
// separators (including zero segments), `*` and `?` match within one
// segment (docs/policy-v0.md).
func Match(glob, path string) bool {
	re := compileGlob(glob)
	return re.MatchString(path)
}

// MatchAny reports whether path matches any glob.
func MatchAny(globs []string, path string) bool {
	for _, g := range globs {
		if Match(g, path) {
			return true
		}
	}
	return false
}

// Overlap reports whether two glob sets could match a common path. It is
// conservative: two globs overlap when either matches the other's literal
// prefix, or both have a `**`.
func Overlap(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if globsOverlap(x, y) {
				return true
			}
		}
	}
	return false
}

func globsOverlap(x, y string) bool {
	if x == y {
		return true
	}
	px, py := literalPrefix(x), literalPrefix(y)
	if strings.HasPrefix(px, py) || strings.HasPrefix(py, px) {
		return true
	}
	return Match(x, py) || Match(y, px)
}

func literalPrefix(glob string) string {
	if i := strings.IndexAny(glob, "*?["); i >= 0 {
		return glob[:i]
	}
	return glob
}

func compileGlob(glob string) *regexp.Regexp {
	globMu.Lock()
	defer globMu.Unlock()
	if re, ok := globCache[glob]; ok {
		return re
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				i++
				if i+1 < len(glob) && glob[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re := regexp.MustCompile(b.String())
	globCache[glob] = re
	return re
}
