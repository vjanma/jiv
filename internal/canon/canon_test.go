package canon

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
)

// RFC 8785 Appendix test vector (input written with JSON escapes).
const rfcInput = `{
  "numbers": [333333333.33333329, 1E30, 4.50, 2e-3, 0.000000000000000000000000001],
  "string": "\u20ac$\u000F\u000aA'\u0042\u0022\u005c\\\"\u002f",
  "literals": [null, true, false]
}`

const rfcWant = "{\"literals\":[null,true,false],\"numbers\":[333333333.3333333,1e+30,4.5,0.002,1e-27],\"string\":\"€$\\u000f\\nA'B\\\"\\\\\\\\\\\"/\"}"

func TestRFC8785Vector(t *testing.T) {
	got, err := Bytes([]byte(rfcInput))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != rfcWant {
		t.Fatalf("got  %s\nwant %s", got, rfcWant)
	}
}

func TestKeyOrderUTF16(t *testing.T) {
	// RFC 8785 3.2.3: keys sort by UTF-16 code units. U+20AC < U+D83D (emoji surrogate) < U+FF5E.
	in := "{\"～\":1,\"\U0001F600\":2,\"€\":3,\"a\":4,\"A\":5}"
	got, err := Bytes([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\"A\":5,\"a\":4,\"€\":3,\"\U0001F600\":2,\"～\":1}"
	if string(got) != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestNumbers(t *testing.T) {
	cases := map[float64]string{
		0: "0", 1: "1", -1: "-1", 1.5: "1.5", 100: "100", 1e21: "1e+21", 1e20: "100000000000000000000",
		0.000001: "0.000001", 0.0000001: "1e-7", 123456789012345680000: "123456789012345680000",
		math.Copysign(0, -1): "0", 5e-324: "5e-324", 1.7976931348623157e308: "1.7976931348623157e+308",
	}
	for f, want := range cases {
		if got := formatNumber(f); got != want {
			t.Errorf("%v: got %s want %s", f, got, want)
		}
	}
}

func TestRejectsNaNAndDuplicates(t *testing.T) {
	if _, err := Value(math.NaN()); err == nil {
		t.Fatal("NaN accepted")
	}
	if _, err := Bytes([]byte(`{"a":1,"a":2}`)); err == nil {
		t.Fatal("duplicate key accepted")
	}
}

func TestIdempotent(t *testing.T) {
	in := []byte(`{"z":[1,2,{"b":"x","a":null}],"a":{"k":1.0e2},"m":"é\t"}`)
	once, err := Bytes(in)
	if err != nil {
		t.Fatal(err)
	}
	twice, err := Bytes(once)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(once, twice) {
		t.Fatalf("not idempotent: %s vs %s", once, twice)
	}
	var v any
	if err := json.Unmarshal(once, &v); err != nil {
		t.Fatalf("canonical output is not valid JSON: %v", err)
	}
}

func TestTypedValues(t *testing.T) {
	type S struct {
		B int    `json:"b"`
		A string `json:"a"`
	}
	got, err := Value(S{B: 2, A: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"a":"x","b":2}` {
		t.Fatalf("got %s", got)
	}
}

// Property: canonicalizing canonical bytes is the identity (T-10).
func TestPropertyIdempotentRandom(t *testing.T) {
	seed := uint64(0x9e3779b97f4a7c15)
	next := func() uint64 { seed ^= seed << 13; seed ^= seed >> 7; seed ^= seed << 17; return seed }
	var gen func(depth int) any
	gen = func(depth int) any {
		switch next() % 7 {
		case 0:
			return nil
		case 1:
			return next()%2 == 0
		case 2:
			return math.Float64frombits(next()&^(0x7ff<<52) | (uint64(next()%2000+100) << 52)) // finite, varied exponent
		case 3:
			return float64(int64(next()%2000000) - 1000000)
		case 4:
			return randString(next)
		case 5:
			if depth > 3 {
				return "leaf"
			}
			a := []any{}
			for i := uint64(0); i < next()%4; i++ {
				a = append(a, gen(depth+1))
			}
			return a
		default:
			if depth > 3 {
				return 1.0
			}
			m := map[string]any{}
			for i := uint64(0); i < next()%5; i++ {
				m[randString(next)+"k"] = gen(depth + 1)
			}
			return m
		}
	}
	for i := 0; i < 500; i++ {
		v := gen(0)
		once, err := Value(v)
		if err != nil {
			t.Fatal(err)
		}
		twice, err := Bytes(once)
		if err != nil {
			t.Fatalf("re-parse of %s: %v", once, err)
		}
		if !bytes.Equal(once, twice) {
			t.Fatalf("not idempotent:\n%s\n%s", once, twice)
		}
	}
}

func randString(next func() uint64) string {
	runes := []rune{'a', '"', '\\', '\n', 'é', '€', '\x01', '/', '\U0001F600', '～', 'Z'}
	var s []rune
	for i := uint64(0); i < next()%8; i++ {
		s = append(s, runes[next()%uint64(len(runes))])
	}
	return string(s)
}
