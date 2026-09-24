// Unit tests for the '?'-placeholder rewriter (package pg internal).
package pg

import "testing"

func TestRewrite(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"no placeholders", `SELECT seq FROM head WHERE one = 1`, `SELECT seq FROM head WHERE one = 1`},
		{"numbered in order", `WHERE id = ? AND rel = ?`, `WHERE id = $1 AND rel = $2`},
		{"literal untouched", `WHERE name = 'who? says'`, `WHERE name = 'who? says'`},
		{"escaped quote in literal", `VALUES ('it''s ?', ?)`, `VALUES ('it''s ?', $1)`},
		{"after literal closes", `WHERE a = 'x' AND b = ?`, `WHERE a = 'x' AND b = $1`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rewrite(tc.in); got != tc.want {
				t.Fatalf("rewrite(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
