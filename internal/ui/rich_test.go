package ui_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/ui"
)

// Text around the parts is escaped, so a translation can't inject markup;
// only the parts render as HTML, in the order the message places them.
func TestRichEscapesTextAndPlacesParts(t *testing.T) {
	var b bytes.Buffer
	err := ui.Rich(`<script>x</script> %[2]s then %[1]s`, ui.Code("first"), ui.Code("<second>")).Render(context.Background(), &b)
	if err != nil {
		t.Fatal(err)
	}
	want := `&lt;script&gt;x&lt;/script&gt; <code class="ui-code">&lt;second&gt;</code> then <code class="ui-code">first</code>`
	if got := b.String(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
