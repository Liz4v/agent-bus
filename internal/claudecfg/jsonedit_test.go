package claudecfg

import (
	"strings"
	"testing"
)

func TestObjectKeepsOrderAndRawValues(t *testing.T) {
	in := `{
 "zeta": 12345678901234567890123,
 "alpha": {"n": 1.50, "s": "café <b> é"},
 "mid": [1, 2,   3]
}`
	o, err := ParseObject([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(o.Keys(), ","); got != "zeta,alpha,mid" {
		t.Fatalf("keys %s", got)
	}
	o.Set("alpha", []byte(`{"x":1}`)) // keeps its place
	o.Set("new", []byte(`true`))
	out, err := o.Encode()
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{"12345678901234567890123", `"new": true`, `"x": 1`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if !(strings.Index(s, "zeta") < strings.Index(s, "alpha") && strings.Index(s, "alpha") < strings.Index(s, "mid") && strings.Index(s, "mid") < strings.Index(s, "new")) {
		t.Errorf("order lost:\n%s", s)
	}
	// untouched raw values survive byte for byte (apart from indentation)
	o2, _ := ParseObject([]byte(in))
	out2, _ := o2.Encode()
	for _, want := range []string{`"café <b> é"`, "1.50"} {
		if !strings.Contains(string(out2), want) {
			t.Errorf("raw value %q changed:\n%s", want, out2)
		}
	}
	if !strings.HasSuffix(s, "}\n") || !strings.Contains(s, "\n  \"zeta\"") {
		t.Errorf("indent:\n%s", s)
	}
}

func TestObjectDeleteAndDuplicates(t *testing.T) {
	o, err := ParseObject([]byte(`{"a":1,"b":2,"a":3}`))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := o.Get("a")
	if string(v) != "3" || o.Len() != 2 {
		t.Fatalf("a=%s len=%d", v, o.Len())
	}
	o.Delete("a")
	o.Delete("missing")
	if strings.Join(o.Keys(), ",") != "b" {
		t.Fatalf("keys %v", o.Keys())
	}
	if _, ok := o.Get("a"); ok {
		t.Error("a still there")
	}
}

func TestObjectBlankAndInvalid(t *testing.T) {
	for _, blank := range []string{"", "  \n"} {
		o, err := ParseObject([]byte(blank))
		if err != nil || o.Len() != 0 {
			t.Fatalf("blank %q: %v", blank, err)
		}
		out, _ := o.Encode()
		if string(out) != "{}\n" {
			t.Errorf("empty encode %q", out)
		}
	}
	for _, bad := range []string{`[1]`, `"x"`, `{"a":`, `{"a":1} x`, `nope`, `{"a":1}{"b":2}`, `null`} {
		if _, err := ParseObject([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestMarshalDoesNotEscapeHTML(t *testing.T) {
	raw, err := Marshal(map[string]string{"c": "a<b>&"})
	if err != nil || string(raw) != `{"c":"a<b>&"}` {
		t.Fatalf("%s %v", raw, err)
	}
}
