package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/Adam-Evans/ghost-stack/internal/ops"
	"github.com/Adam-Evans/ghost-stack/internal/ui"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

func (s *server) ops(w http.ResponseWriter, r *http.Request) {
	page := s.opsPage(r.URL.Query())
	if r.URL.Query().Get("speed") == "1" {
		sp := s.measureOps(r.Context())
		page.Speed = &sp
	}
	s.render(w, r, http.StatusOK, view.Ops(page))
}

func (s *server) opsTasks(w http.ResponseWriter, r *http.Request) {
	page := s.opsPage(r.URL.Query())
	s.respond(w, r, http.StatusOK, view.Ops(page), view.OpsTasks(page.Tasks))
}

func (s *server) opsAction(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	switch r.PathValue("action") {
	case "complete":
		err = s.Ops.Complete(id, "you")
	case "escalate":
		err = s.Ops.Escalate(id, "you")
	default:
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, ops.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !isHTMX(r) {
		http.Redirect(w, r, "/ops", http.StatusSeeOther)
		return
	}
	r.ParseForm()
	s.render(w, r, http.StatusOK, view.OpsTasks(s.opsTable(r.PostForm)))
}

// streamOps pushes the shared regions every tick, then signals "tasks" so each
// tab re-fetches its task rows with its own filters.
func (s *server) streamOps(w http.ResponseWriter, r *http.Request) {
	changes := s.Ops.Changes(r.Context())
	stream(w, r, changes, func(context.Context) (templ.Component, error) {
		return view.OpsUpdate(s.Ops.Snapshot(time.Now())), nil
	}, "tasks")
}

func (s *server) opsSpeed(w http.ResponseWriter, r *http.Request) {
	if !isHTMX(r) {
		http.Redirect(w, r, "/ops?speed=1", http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, view.OpsSpeed(s.measureOps(r.Context())))
}

func (s *server) opsPage(v url.Values) view.OpsPage {
	return view.OpsPage{Snap: s.Ops.Snapshot(time.Now()), Tasks: s.opsTable(v)}
}

var opsLimits = ui.TableLimits{PageSize: 25, MaxPageSize: 100}

// opsTable is one page of tasks for the filters and page in v.
func (s *server) opsTable(v url.Values) view.OpsTable {
	q := ui.ParseTableQuery(v, opsLimits)
	f := opsFilter(v)
	f.Q = q.Search
	tasks, counts := s.Ops.Tasks(f)
	q = q.Clamp(len(tasks))
	end := min(q.Offset()+q.PageSize, len(tasks))
	return view.OpsTable{Tasks: tasks[q.Offset():end], Counts: counts, Filter: f, Query: q, Total: len(tasks)}
}

// measureOps renders the console the way a request would and reports what it costs.
func (s *server) measureOps(ctx context.Context) view.Speed {
	const runs = 40
	page := s.opsPage(nil)
	durs := make([]time.Duration, runs)
	var html []byte
	for i := range durs {
		var buf bytes.Buffer
		start := time.Now()
		view.Ops(page).Render(ctx, &buf)
		durs[i] = time.Since(start)
		html = buf.Bytes()
	}
	slices.Sort(durs)

	var update, rows bytes.Buffer
	view.OpsUpdate(page.Snap).Render(ctx, &update)
	view.OpsTasks(page.Tasks).Render(ctx, &rows)

	return view.Speed{
		Runs:          runs,
		RenderMedian:  durs[runs/2],
		RenderP95:     durs[runs*95/100],
		HTMLBytes:     len(html),
		HTMLGzipBytes: gzipLen(html),
		Elements:      countElements(html),
		UpdateBytes:   update.Len(),
		TasksBytes:    rows.Len(),
		JSBytes:       s.Assets.Size("vendor/"),
		AppJSBytes:    s.Assets.Size("js/ui.js"),
		CSSBytes:      s.Assets.Size("css/"),
	}
}

func opsFilter(v url.Values) ops.Filter {
	p, _ := strconv.Atoi(v.Get("p"))
	st := ops.Status(v.Get("status"))
	if !slices.Contains(ops.Statuses, st) {
		st = ""
	}
	return ops.Filter{Q: v.Get("q"), Status: st, Priority: min(max(p, 0), 3)}
}

func gzipLen(b []byte) int {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write(b)
	zw.Close()
	return buf.Len()
}

// countElements counts opening tags, a fair proxy for DOM size.
func countElements(html []byte) int {
	n := 0
	for i := 0; i+1 < len(html); i++ {
		if html[i] == '<' && (html[i+1] >= 'a' && html[i+1] <= 'z' || html[i+1] >= 'A' && html[i+1] <= 'Z') {
			n++
		}
	}
	return n
}
