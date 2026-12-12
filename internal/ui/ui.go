// Package ui is the app's component kit: templ components whose look comes
// entirely from styles/ui.css and the tokens in styles/theme.css. Pages build
// from these, so changing the theme file restyles everything.
//
// Every component takes Attrs for one-off attributes (hx-*, data-*, aria-*)
// and Class for one-off classes; prefer changing ui.css over piling on classes.
package ui

import (
	"strings"

	"github.com/a-h/templ"
)

// Variant is a button's emphasis.
type Variant string

const (
	Primary   Variant = "primary"
	Secondary Variant = "secondary"
	Ghost     Variant = "ghost"
	Danger    Variant = "danger"
)

// Size is a control's size; the zero value is medium.
type Size string

const (
	Small  Size = "sm"
	Medium Size = ""
	Large  Size = "lg"
)

// Tone colours badges and alerts.
type Tone string

const (
	Neutral Tone = "neutral"
	Accent  Tone = "primary"
	Info    Tone = "info"
	Success Tone = "success"
	Warning Tone = "warning"
	Error   Tone = "danger"
)

func (t Tone) class() string {
	if t == "" {
		t = Neutral
	}
	return "ui-tone-" + string(t)
}

// ButtonProps configures Button.
type ButtonProps struct {
	Variant Variant // default Primary
	Size    Size
	Type    string // submit (the HTML default), button or reset
	Href    string // render a link styled as a button
	Block   bool   // full width
	// Busy shows a spinner while htmx has a request in flight on this button or
	// its form. Pair it with hx-disable on the form to stop double submits.
	Busy     bool
	Disabled bool
	Class    string
	Attrs    templ.Attributes
}

// kind is the button's type. An invoker defaults to "button" so it never
// submits the form it sits in.
func (b ButtonProps) kind() string {
	if b.Type != "" {
		return b.Type
	}
	if _, ok := b.Attrs["commandfor"]; ok {
		return "button"
	}
	return "submit"
}

func (b ButtonProps) classes() string {
	v := b.Variant
	if v == "" {
		v = Primary
	}
	c := []string{"ui-btn", "ui-btn-" + string(v)}
	if b.Size != Medium {
		c = append(c, "ui-btn-"+string(b.Size))
	}
	if b.Block {
		c = append(c, "ui-btn-block")
	}
	if b.Class != "" {
		c = append(c, b.Class)
	}
	return strings.Join(c, " ")
}

// Control describes one form control: its name, label and messages. ID
// defaults to Name. Error marks the control invalid and is announced; Hint is
// read with the control. Attrs carries everything else (autocomplete,
// placeholder, minlength, hx-*).
type Control struct {
	Name, ID  string
	Label     string
	HideLabel bool // keep the label for screen readers only
	Hint      string
	Error     string
	Required  bool
	Disabled  bool
	Class     string
	Attrs     templ.Attributes
}

func (c Control) id() string {
	if c.ID != "" {
		return c.ID
	}
	return c.Name
}

func (c Control) describedBy() string {
	var ids []string
	if c.Hint != "" {
		ids = append(ids, c.id()+"-hint")
	}
	if c.Error != "" {
		ids = append(ids, c.id()+"-error")
	}
	return strings.Join(ids, " ")
}

func (c Control) aria() templ.Attributes {
	a := templ.Attributes{}
	if d := c.describedBy(); d != "" {
		a["aria-describedby"] = d
	}
	if c.Error != "" {
		a["aria-invalid"] = "true"
	}
	return a
}

// Option is one choice in a select or radio group.
type Option struct {
	Lang         string // the option's own language, when it differs from the page's
	Value, Label string
}

// Opens makes any button open the modal with this id, with or without
// JavaScript (invoker commands are HTML).
func Opens(modalID string) templ.Attributes {
	return templ.Attributes{"commandfor": modalID, "command": "show-modal"}
}

// Closes makes a button close the modal with this id.
func Closes(modalID string) templ.Attributes {
	return templ.Attributes{"commandfor": modalID, "command": "close"}
}

func join(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " ")
}

func or[T ~string](v, fallback T) T {
	if v == "" {
		return fallback
	}
	return v
}

func flag(on bool, class string) string {
	if on {
		return class
	}
	return ""
}
