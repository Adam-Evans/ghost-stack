package ui

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

var limits = TableLimits{Sortable: []string{"name", "amount"}, DefaultSort: "name", PageSize: 10, MaxPageSize: 50}

func TestParseTableQueryFallsBackOnBadInput(t *testing.T) {
	long := strings.Repeat("é", 300)
	cases := []struct {
		name, raw string
		want      TableQuery
	}{
		{"empty", "", TableQuery{Sort: "name", Page: 1, PageSize: 10}},
		{"valid", "q=ada&sort=amount&dir=desc&page=3&size=25", TableQuery{Search: "ada", Sort: "amount", Desc: true, Page: 3, PageSize: 25}},
		{"unknown sort column", "sort=password%3Bdrop+table&dir=desc", TableQuery{Sort: "name", Page: 1, PageSize: 10}},
		{"sort is case sensitive", "sort=NAME", TableQuery{Sort: "name", Page: 1, PageSize: 10}},
		{"odd direction is ascending", "sort=amount&dir=sideways", TableQuery{Sort: "amount", Page: 1, PageSize: 10}},
		{"page zero", "page=0", TableQuery{Sort: "name", Page: 1, PageSize: 10}},
		{"negative page", "page=-4", TableQuery{Sort: "name", Page: 1, PageSize: 10}},
		{"page not a number", "page=2abc", TableQuery{Sort: "name", Page: 1, PageSize: 10}},
		{"page overflow", "page=99999999999999999999", TableQuery{Sort: "name", Page: 1, PageSize: 10}},
		{"size over max", "size=100000", TableQuery{Sort: "name", Page: 1, PageSize: 50}},
		{"size zero", "size=0", TableQuery{Sort: "name", Page: 1, PageSize: 10}},
		{"search trimmed", "q=++ada++", TableQuery{Search: "ada", Sort: "name", Page: 1, PageSize: 10}},
		{"invalid utf-8 dropped", "q=a%ffb", TableQuery{Search: "ab", Sort: "name", Page: 1, PageSize: 10}},
		{"long search capped at 200 runes", "q=" + url.QueryEscape(long), TableQuery{Search: strings.Repeat("é", 200), Sort: "name", Page: 1, PageSize: 10}},
	}
	for _, c := range cases {
		v, err := url.ParseQuery(c.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := ParseTableQuery(v, limits); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestTableQueryRoundTripsAndClamps(t *testing.T) {
	q := TableQuery{Search: "a&b=c", Sort: "amount", Desc: true, Page: 4, PageSize: 10}
	if got := ParseTableQuery(q.Values(), limits); got != q {
		t.Errorf("round trip: got %+v, want %+v", got, q)
	}
	if got := q.Clamp(25).Page; got != 3 {
		t.Errorf("page 4 of 25 rows at 10 a page clamps to 3, got %d", got)
	}
	if got := q.Clamp(0).Page; got != 1 {
		t.Errorf("no rows clamps to page 1, got %d", got)
	}
}

type row struct {
	Name   string
	Amount int
}

func render(t *testing.T, c templ.Component) string {
	t.Helper()
	var b strings.Builder
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestTableRendersSortStatePagingAndCallbacks(t *testing.T) {
	text := func(s string) templ.Component { return templ.Raw(templ.EscapeString(s)) }
	html := render(t, Table(TableProps[row]{
		ID: "people", Caption: "People", Path: "/people", Search: "Search people",
		Columns: []Column[row]{
			{Label: "Name", Key: "name", Cell: func(r row) templ.Component { return text("<" + r.Name + ">") }},
			{Label: "Amount", Key: "amount", Priority: 2, Align: End, Cell: func(r row) templ.Component { return text("£" + string(rune('0'+r.Amount))) }},
		},
		Rows:    []row{{"ada", 1}, {"bob", 2}},
		Total:   12,
		Query:   TableQuery{Sort: "amount", Desc: true, Page: 1, PageSize: 10},
		RowKey:  func(r row) string { return "id " + r.Name },
		Actions: func(r row) templ.Component { return text("act-" + r.Name) },
	}))
	for _, want := range []string{
		`aria-sort="descending"`,                             // the sorted column says so
		`href="/people?dir=asc&amp;size=10&amp;sort=name"`,   // another column sorts ascending from page 1
		`href="/people?dir=asc&amp;size=10&amp;sort=amount"`, // clicking the sorted column flips it
		`&lt;ada&gt;`, `act-bob`, // callbacks render, escaped
		`1–2 of 12`, `Page 1 of 2`,
		`href="/people?dir=desc&amp;page=2&amp;size=10&amp;sort=amount"`,
		`id="people-row-id-ada"`, // row keys are made safe for id
		`ui-table-has-p2`, `class="ui-detail-p2"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(html, `Previous</a>`) {
		t.Error("page 1 must not link to a previous page")
	}
}
