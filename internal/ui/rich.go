package ui

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/a-h/templ"
)

// Rich translates a sentence that has markup in it: msg marks each part
// (code, a link, emphasis) with %[n]s, and the translation may move them.
//
//	@ui.Rich(`Run %[1]s, then %[2]s.`, ui.Code("task init"), ui.Code("task dev"))
//
// msg must be a constant: it is the catalogue key.
func Rich(msg string, parts ...templ.Component) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		// Each part is formatted as a marker the text can't contain, then the
		// translated sentence is cut at the markers and the parts rendered there.
		args := make([]any, len(parts))
		for i := range parts {
			args[i] = fmt.Sprintf("\x00%d\x00", i)
		}
		pieces := strings.Split(i18n.T(ctx, msg, args...), "\x00")
		for i, piece := range pieces {
			if i%2 == 0 {
				if _, err := io.WriteString(w, templ.EscapeString(piece)); err != nil {
					return err
				}
				continue
			}
			n, err := strconv.Atoi(piece)
			if err != nil || n >= len(parts) {
				return fmt.Errorf("ui.Rich %q: bad part %q", msg, piece)
			}
			if err := parts[n].Render(ctx, w); err != nil {
				return err
			}
		}
		return nil
	})
}
