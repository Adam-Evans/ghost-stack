package web

import "testing"

func TestUnchangedRegionsAreLeftOut(t *testing.T) {
	sent := map[string]string{}
	a := `<hx-partial hx-target="#a">1</hx-partial><hx-partial hx-target="#b">x</hx-partial>`
	if got := unchangedRemoved(a, sent); got != a {
		t.Fatalf("first send = %q, want everything", got)
	}
	b := `<hx-partial hx-target="#a">2</hx-partial><hx-partial hx-target="#b">x</hx-partial>`
	if got, want := unchangedRemoved(b, sent), `<hx-partial hx-target="#a">2</hx-partial>`; got != want {
		t.Fatalf("second send = %q, want %q", got, want)
	}
	if got := unchangedRemoved(b, sent); got != "" {
		t.Fatalf("identical send = %q, want nothing", got)
	}
	if got := unchangedRemoved("<p>plain</p>", sent); got != "<p>plain</p>" {
		t.Fatalf("non-partial HTML = %q, want it untouched", got)
	}
}
