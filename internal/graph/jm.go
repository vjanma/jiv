package graph

import "encoding/json"

// jm is a decoded JSON object with typed accessors. Missing or mistyped
// fields return zero values; schema validation has already run by the time
// these are used, so the zero values are for optional fields only.
type jm map[string]any

func (m jm) str(k string) string {
	s, _ := m[k].(string)
	return s
}

func (m jm) obj(k string) jm {
	o, _ := m[k].(map[string]any)
	return jm(o)
}

func (m jm) arr(k string) []any {
	a, _ := m[k].([]any)
	return a
}

func (m jm) strs(k string) []string {
	var out []string
	for _, v := range m.arr(k) {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (m jm) objs(k string) []jm {
	var res []jm
	for _, v := range m.arr(k) {
		if o, ok := v.(map[string]any); ok {
			res = append(res, jm(o))
		}
	}
	return res
}

func (m jm) boolean(k string) bool {
	b, _ := m[k].(bool)
	return b
}

func (m jm) num(k string) float64 {
	switch v := m[k].(type) {
	case float64:
		return v
	case json.Number:
		f, _ := v.Float64()
		return f
	case int:
		return float64(v)
	case int64:
		return float64(v)
	}
	return 0
}

func (m jm) has(k string) bool {
	_, ok := m[k]
	return ok
}

// digestOf reads a {kind, value} pair at k.
func (m jm) digestOf(k string) (kind, value string) {
	d := m.obj(k)
	return d.str("kind"), d.str("value")
}
