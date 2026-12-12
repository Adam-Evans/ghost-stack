package ui

import (
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"
)

// Align sets which side of its column a cell's content sits on.
type Align string

const (
	Start Align = ""
	End   Align = "end" // numbers and money
)

// Column is one column of a Table.
type Column[T any] struct {
	Label string
	// Key names the column in the sort query; leave it empty for a column that
	// can't be sorted. List the same keys in TableLimits.Sortable.
	Key string
	// Priority 1 (or 0) always shows. As the table's box narrows, priority 3
	// columns hide below 60rem and priority 2 below 40rem; their values move
	// into a row's details, opened by the toggle at the start of the row.
	Priority int
	Align    Align
	// Cell renders this column for one row: the callback that turns your data
	// into HTML.
	Cell func(T) templ.Component
}

// TableProps configures Table.
type TableProps[T any] struct {
	ID      string // unique on the page; the table swaps itself by this ID
	Caption string // names the table for screen readers
	Path    string // the URL that serves this table, e.g. "/invoices"
	Columns []Column[T]
	Rows    []T // the current page only
	Total   int // rows matching the search, across all pages
	Query   TableQuery
	// RowKey identifies a row (e.g. its ID); RowLabel names it in the row
	// toggle ("More about …"), defaulting to the key.
	RowKey, RowLabel func(T) string
	// Actions renders the last cell of a row: links, or forms posting to your
	// handlers. Put Query.Hidden() in a form to come back to the same view.
	Actions func(T) templ.Component
	Filters templ.Component // extra controls inside the search form
	// Keep holds the filters' current values, so sort and page links keep them.
	Keep   url.Values
	Search string // the search box's label; empty hides the box
	Empty  string // shown when no row matches
	// Attrs go on the table's outer element, e.g. to refresh it live:
	// hx-get, hx-trigger and hx-include="#<ID>-form, #<ID>-page" (the form
	// holds the search and filters; #<ID>-page the page being shown).
	Attrs templ.Attributes
	// Refreshes marks a table that updates itself (polling, server push). Its
	// result count then isn't a live region, so screen readers aren't
	// interrupted every time the data moves.
	Refreshes bool
	// StickyFirst pins the first column while the rest scroll sideways: for
	// tables people read across, where hiding columns would lose the point.
	StickyFirst bool
}

// TableQuery is the view a request asks for: search, sort and page. Build it
// with ParseTableQuery so every value is one the table allows.
type TableQuery struct {
	Search   string
	Sort     string
	Desc     bool
	Page     int
	PageSize int
}

// TableLimits says which views a table allows.
type TableLimits struct {
	Sortable    []string
	DefaultSort string
	DefaultDesc bool
	PageSize    int // default 20
	MaxPageSize int // default 100
}

const maxSearch = 200

// ParseTableQuery reads q, sort, dir, page and size from a request's query.
// Anything unknown, malformed or out of range falls back to a default, so the
// result is always safe to hand to a store.
func ParseTableQuery(v url.Values, l TableLimits) TableQuery {
	if l.PageSize <= 0 {
		l.PageSize = 20
	}
	if l.MaxPageSize <= 0 {
		l.MaxPageSize = 100
	}
	q := TableQuery{Sort: l.DefaultSort, Desc: l.DefaultDesc, Page: 1, PageSize: l.PageSize}
	q.Search = strings.TrimSpace(v.Get("q"))
	if !utf8.ValidString(q.Search) {
		q.Search = strings.ToValidUTF8(q.Search, "")
	}
	if utf8.RuneCountInString(q.Search) > maxSearch {
		q.Search = string([]rune(q.Search)[:maxSearch])
	}
	if s := v.Get("sort"); slices.Contains(l.Sortable, s) {
		q.Sort = s
		q.Desc = v.Get("dir") == "desc"
	}
	if n, err := strconv.Atoi(v.Get("page")); err == nil && n > 0 {
		q.Page = n
	}
	if n, err := strconv.Atoi(v.Get("size")); err == nil && n > 0 {
		q.PageSize = min(n, l.MaxPageSize)
	}
	return q
}

// Offset is the number of rows before this page.
func (q TableQuery) Offset() int { return (q.Page - 1) * q.PageSize }

// Clamp moves a page past the end back to the last page.
func (q TableQuery) Clamp(total int) TableQuery {
	if last := q.pages(total); q.Page > last {
		q.Page = last
	}
	return q
}

func (q TableQuery) pages(total int) int {
	return max(1, (total+q.PageSize-1)/q.PageSize)
}

// Values encodes the query for a link.
func (q TableQuery) Values() url.Values {
	v := url.Values{}
	if q.Search != "" {
		v.Set("q", q.Search)
	}
	if q.Sort != "" {
		v.Set("sort", q.Sort)
		if q.Desc {
			v.Set("dir", "desc")
		} else {
			v.Set("dir", "asc")
		}
	}
	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	v.Set("size", strconv.Itoa(q.PageSize))
	return v
}

func (q TableQuery) pairs() [][2]string {
	v := q.Values()
	keys := slices.Sorted(maps.Keys(v))
	var out [][2]string
	for _, k := range keys {
		for _, val := range v[k] {
			out = append(out, [2]string{k, val})
		}
	}
	return out
}

// URL is path with the query encoded.
func (q TableQuery) URL(path string) string {
	return path + "?" + q.Values().Encode()
}

type tableView struct {
	ID, Caption, Path, Search, Empty   string
	Cols                               []tableCol
	Rows                               []tableRow
	HasActions, StickyFirst, Refreshes bool
	Filters                            templ.Component
	Attrs                              templ.Attributes
	Query                              TableQuery
	Total, From, To, Pages             int
	Prev, Next                         string
	HasP2, HasP3                       bool
}

type tableCol struct {
	Label, Href, Sorted string // Sorted is "ascending", "descending" or ""
	Priority            int
	Align               Align
}

type tableRow struct {
	Key, Label string
	Cells      []templ.Component
	Actions    templ.Component
}

// Table is a server-driven data table: search, sortable columns, pages and
// row actions, all as plain links and forms, swapped in place by htmx when
// it's there. Your handler parses the query (ParseTableQuery), fetches one
// page, and renders the table again; for an htmx request render only Table.
func Table[T any](p TableProps[T]) templ.Component {
	q := p.Query
	if q.PageSize <= 0 {
		q.PageSize = 20
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	v := tableView{
		ID: p.ID, Caption: p.Caption, Path: p.Path, Search: p.Search, Empty: or(p.Empty, "Nothing matches."),
		HasActions: p.Actions != nil, StickyFirst: p.StickyFirst, Refreshes: p.Refreshes, Filters: p.Filters, Attrs: p.Attrs, Query: q,
		Total: p.Total, Pages: q.pages(p.Total),
	}
	if len(p.Rows) > 0 {
		v.From = q.Offset() + 1
		v.To = q.Offset() + len(p.Rows)
	}
	link := func(q TableQuery) string {
		vals := q.Values()
		for k, vs := range p.Keep {
			if vals.Get(k) == "" && slices.ContainsFunc(vs, func(s string) bool { return s != "" }) {
				vals[k] = vs
			}
		}
		return p.Path + "?" + vals.Encode()
	}
	if q.Page > 1 {
		prev := q
		prev.Page--
		v.Prev = link(prev)
	}
	if q.Page < v.Pages {
		next := q
		next.Page++
		v.Next = link(next)
	}
	for _, c := range p.Columns {
		col := tableCol{Label: c.Label, Priority: max(c.Priority, 1), Align: c.Align}
		v.HasP2 = v.HasP2 || col.Priority == 2
		v.HasP3 = v.HasP3 || col.Priority >= 3
		if c.Key != "" {
			s := q
			s.Page = 1
			s.Desc = s.Sort == c.Key && !s.Desc
			s.Sort = c.Key
			col.Href = link(s)
			if q.Sort == c.Key {
				col.Sorted = "ascending"
				if q.Desc {
					col.Sorted = "descending"
				}
			}
		}
		v.Cols = append(v.Cols, col)
	}
	// On a phone the actions move into the row's details with the hidden columns.
	v.HasP2 = v.HasP2 || v.HasActions
	for _, r := range p.Rows {
		row := tableRow{}
		if p.RowKey != nil {
			row.Key = p.RowKey(r)
		}
		row.Label = row.Key
		if p.RowLabel != nil {
			row.Label = p.RowLabel(r)
		}
		for _, c := range p.Columns {
			row.Cells = append(row.Cells, c.Cell(r))
		}
		if p.Actions != nil {
			row.Actions = p.Actions(r)
		}
		v.Rows = append(v.Rows, row)
	}
	return table(v)
}

func (v tableView) span() int {
	n := len(v.Cols) + 1
	if v.HasActions {
		n++
	}
	return n
}

func (c tableCol) class() string {
	return join("ui-col-p"+strconv.Itoa(min(c.Priority, 3)), flag(c.Align == End, "ui-align-end"))
}
