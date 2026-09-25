package docgen

import (
	"bytes"
	"strings"
)

// FirstDiff locates the first diverging line between the committed page and
// fresh generation, so a staleness failure names the divergence instead of
// sending debugging to the CI logs of whichever platform failed. Shared by
// every generator's -check mode.
func FirstDiff(committed, generated []byte) (line int, want, got string, ok bool) {
	scan := func(b []byte) []string {
		return strings.Split(string(bytes.TrimSuffix(b, []byte("\n"))), "\n")
	}
	cw, gw := scan(committed), scan(generated)
	for i := 0; i < len(cw) && i < len(gw); i++ {
		if cw[i] != gw[i] {
			return i + 1, cw[i], gw[i], true
		}
	}
	if len(cw) != len(gw) { // one is a prefix of the other, differing only in trailing lines
		if len(cw) < len(gw) {
			return len(cw) + 1, "<end of committed page>", gw[len(cw)], true
		}
		return len(gw) + 1, cw[len(gw)], "<end of generated page>", true
	}
	return 0, "", "", false
}
