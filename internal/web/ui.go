package web

import (
	"cmp"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/ui"

	"github.com/Adam-Evans/ghost-stack/internal/view"
)

func (s *server) uiGallery(w http.ResponseWriter, r *http.Request) {
	tab := r.URL.Query().Get("tab")
	if !slices.Contains([]string{"invoices", "methods", "usage"}, tab) {
		tab = "invoices"
	}
	s.render(w, r, http.StatusOK, view.UIGallery(tab))
}

func (s *server) uiSample(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, view.UISample())
}

func (s *server) uiToast(w http.ResponseWriter, r *http.Request) {
	s.setFlash(w, i18n.T(r.Context(), "Saved. This notice fades on its own."))
	http.Redirect(w, r, "/ui#toasts", http.StatusSeeOther)
}

var invoiceLimits = ui.TableLimits{
	Sortable:    []string{"id", "customer", "status", "due", "amount"},
	DefaultSort: "due",
	PageSize:    10,
	MaxPageSize: 50,
}

// sampleInvoices is the data table example's data: in memory, made up, and
// shared by every visitor.
var sampleInvoices = struct {
	sync.Mutex
	rows []view.KitInvoice
}{rows: makeInvoices()}

func makeInvoices() []view.KitInvoice {
	names := []string{"Ada Lovelace", "Grace Hopper", "Alan Turing", "Katherine Johnson", "Edsger Dijkstra",
		"Barbara Liskov", "Donald Knuth", "Margaret Hamilton", "Ken Thompson", "Radia Perlman", "Tim Berners-Lee"}
	start := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	var out []view.KitInvoice
	for i := range 57 {
		n := names[i%len(names)]
		status := []string{"paid", "due", "overdue", "paid", "due"}[i%5]
		out = append(out, view.KitInvoice{
			ID:       fmt.Sprintf("INV-%04d", 1001+i),
			Customer: n,
			Email:    strings.ToLower(strings.ReplaceAll(n, " ", ".")) + "@example.com",
			Status:   status,
			Pence:    (i*7919)%250000 + 1500,
			Due:      start.AddDate(0, 0, i*4),
		})
	}
	return out
}

func invoicePage(v url.Values) view.UITablePage {
	q := ui.ParseTableQuery(v, invoiceLimits)
	status := v.Get("status")
	if !slices.Contains(view.KitInvoiceStatuses, status) {
		status = ""
	}
	sampleInvoices.Lock()
	defer sampleInvoices.Unlock()
	needle := strings.ToLower(q.Search)
	var rows []view.KitInvoice
	for _, inv := range sampleInvoices.rows {
		if status != "" && inv.Status != status {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(inv.ID+" "+inv.Customer+" "+inv.Email), needle) {
			continue
		}
		rows = append(rows, inv)
	}
	slices.SortStableFunc(rows, func(a, b view.KitInvoice) int {
		var c int
		switch q.Sort {
		case "id":
			c = strings.Compare(a.ID, b.ID)
		case "customer":
			c = strings.Compare(a.Customer, b.Customer)
		case "status":
			c = strings.Compare(a.Status, b.Status)
		case "amount":
			c = cmp.Compare(a.Pence, b.Pence)
		default:
			c = a.Due.Compare(b.Due)
		}
		if q.Desc {
			return -c
		}
		return c
	})
	q = q.Clamp(len(rows))
	end := min(q.Offset()+q.PageSize, len(rows))
	return view.UITablePage{Rows: rows[q.Offset():end], Total: len(rows), Query: q, Status: status}
}

func (s *server) uiTable(w http.ResponseWriter, r *http.Request) {
	p := invoicePage(r.URL.Query())
	s.respond(w, r, http.StatusOK, view.UITable(p), view.UITableFragment(p))
}

func (s *server) uiInvoicePaid(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	sampleInvoices.Lock()
	i := slices.IndexFunc(sampleInvoices.rows, func(inv view.KitInvoice) bool { return inv.ID == id })
	if i >= 0 {
		sampleInvoices.rows[i].Status = "paid"
	}
	sampleInvoices.Unlock()
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	if isHTMX(r) && r.Header.Get("HX-Request-Type") != "full" {
		s.render(w, r, http.StatusOK, view.UITableFragment(invoicePage(r.PostForm)))
		return
	}
	p := invoicePage(r.PostForm)
	back := p.Query.Values()
	if p.Status != "" {
		back.Set("status", p.Status)
	}
	http.Redirect(w, r, "/ui/table?"+back.Encode(), http.StatusSeeOther)
}

func (s *server) uiPhoto(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 || n > len(view.KitPhotos) {
		http.NotFound(w, r)
		return
	}
	s.respond(w, r, http.StatusOK, view.UIPhoto(n), view.UIPhotoFragment(n))
}
