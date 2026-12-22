package handlers

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/organic-certification-tracker/internal/domain"
	"zenvosoft.com/organic-certification-tracker/internal/platform/audit"
	"zenvosoft.com/organic-certification-tracker/internal/platform/fault"
	"zenvosoft.com/organic-certification-tracker/internal/platform/web"
)

// field describes one form field. The page and the code that reads the form
// use the same description, so label, length and duty cannot differ.
type field struct {
	Name, Label, Kind string // Kind: text, number, date, select, area, check, file, hidden
	Req               bool
	Options           []web.Option
	Hint              string
	Max               int // longest text, 200 when zero
}

// form is a page with one form.
type form struct {
	Title, Intro, Button, Cancel string
	F                            *web.Form
	Fields                       []field
	Multi                        bool    // sends a file
	Done                         *string // message after storing, "Saved." when nil
}

// panel is a small form on the page of a record.
type panel struct {
	Title, Hint, Action, Button string
	F                           *web.Form
	Fields                      []field
	Danger, Multi               bool
	Confirm                     string
}

func newPanel(title, action, button string, fields ...field) panel {
	return panel{Title: title, Action: action, Button: button, Fields: fields, F: web.NewForm(nil)}
}

type link struct {
	Label, Href string
	Main        bool
}

// cell is one value in a table or in a list of facts.
type cell struct {
	Text, Href, Badge, Sub string
	Raw                    string // for the export, when it differs from Text
	Num                    bool
}

func txt(s string) cell           { return cell{Text: s} }
func to(s, href string) cell      { return cell{Text: s, Href: href} }
func mark(kind, text string) cell { return cell{Badge: kind, Text: text} }
func count(n int) cell            { return cell{Text: strconv.Itoa(n), Num: true} }
func number(v float64) cell       { return cell{Text: web.FormatFloat(v), Num: true} }
func (c cell) sub(s string) cell  { c.Sub = s; return c }

func day(d domain.Day) cell {
	if d == "" {
		return cell{Text: "–", Raw: " "}
	}
	return cell{Text: d.String(), Raw: string(d)}
}

// Tight keeps dates and short numbers on one line in a narrow table.
func (c cell) Tight() bool { return len([]rune(c.Text)) <= 14 }

func (c cell) export() string {
	if c.Raw != "" {
		return strings.TrimSpace(c.Raw)
	}
	return c.Text
}

type table struct {
	Title, Hint, Empty string
	Head               []cell
	Rows               [][]cell
}

// newTable makes a table. A heading that begins with # is for numbers.
func newTable(title, empty string, head ...string) table {
	t := table{Title: title, Empty: empty}
	for _, h := range head {
		name, isNum := strings.CutPrefix(h, "#")
		t.Head = append(t.Head, cell{Text: name, Num: isNum})
	}
	return t
}

func (t *table) add(cells ...cell) { t.Rows = append(t.Rows, cells) }

type fact struct {
	Label string
	Value cell
}

type notice struct{ Kind, Text string }

// record is the page of one record.
type record struct {
	Title, Sub string
	Status     cell
	Links      []link
	Notices    []notice
	Facts      []fact
	Tables     []table
	Panels     []panel
	History    []audit.Entry
}

// listing is a page with a filter, one table and an export.
type listing struct {
	Title, Intro string
	Links        []link
	F            *web.Form
	Fields       []field
	Table        table
	Pager        web.Pager
	Export       string
}

type builder func(c *web.Ctx) (listing, error)

// shown renders a list with pages. The address of the export is the address
// of the page with .csv at the end.
func shown(build builder) web.Handler {
	return func(c *web.Ctx) error {
		l, err := build(c)
		if err != nil {
			return err
		}
		if l.F == nil {
			l.F = query(c, l.Fields)
		}
		q := url.Values{}
		for _, f := range l.Fields {
			q.Set(f.Name, l.F.Get(f.Name))
		}
		l.Export = c.R.URL.Path + ".csv"
		if len(q) > 0 {
			l.Export += "?" + q.Encode()
		}
		l.Table.Rows, l.Pager = web.Paginate(c, l.Table.Rows, 40)
		return c.Render("list", l.Title, l)
	}
}

func exported(name string, build builder) web.Handler {
	return func(c *web.Ctx) error {
		l, err := build(c)
		if err != nil {
			return err
		}
		head := make([]string, len(l.Table.Head))
		for i, h := range l.Table.Head {
			head[i] = h.Text
		}
		rows := make([][]string, 0, len(l.Table.Rows))
		for _, r := range l.Table.Rows {
			row := make([]string, len(r))
			for i, x := range r {
				if row[i] = x.export(); x.Sub != "" {
					row[i] += " (" + x.Sub + ")"
				}
			}
			rows = append(rows, row)
		}
		return c.CSV(name, head, rows)
	}
}

// query fills the filter fields from the address.
func query(c *web.Ctx, fields []field) *web.Form {
	f := web.NewForm(nil)
	for _, x := range fields {
		f.Values.Set(x.Name, c.Query(x.Name))
	}
	return f
}

// reader reads form values by the description of the fields.
type reader struct {
	f      *web.Form
	fields map[string]field
}

func newReader(f *web.Form, fields []field) reader {
	r := reader{f, map[string]field{}}
	for _, x := range fields {
		r.fields[x.Name] = x
	}
	return r
}

func (r reader) text(name string) string {
	x := r.fields[name]
	if x.Max == 0 {
		x.Max = 200
	}
	return r.f.Text(name, x.Label, x.Max, x.Req)
}

func (r reader) num(name string, lo, hi float64) float64 {
	return r.f.Float(name, r.fields[name].Label, lo, hi, r.fields[name].Req)
}

func (r reader) whole(name string, lo, hi int64) int64 {
	return r.f.Int(name, r.fields[name].Label, lo, hi, r.fields[name].Req)
}

func (r reader) day(name string) domain.Day {
	return domain.DayOf(r.f.Date(name, r.fields[name].Label, r.fields[name].Req))
}

func (r reader) choice(name string) string {
	return r.f.Choice(name, r.fields[name].Label, r.fields[name].Options, r.fields[name].Req)
}

func (r reader) id(name string) int64 {
	return r.f.ID(name, r.fields[name].Label, r.fields[name].Req)
}

func (r reader) yes(name string) bool { return r.f.Bool(name) }

// run shows a form page, or reads and stores it when it was sent. store
// returns the page to open next.
func run(c *web.Ctx, p form, values map[string]string, store func(r reader) (string, error)) error {
	if p.Button == "" {
		p.Button = "Save"
	}
	for _, f := range p.Fields {
		p.Multi = p.Multi || f.Kind == "file"
	}
	if c.R.Method == http.MethodGet {
		p.F = web.NewForm(values)
		return c.Render("form", p.Title, p)
	}
	p.F = c.Form()
	path, err := store(newReader(p.F, p.Fields))
	if p.F.OK() && err == nil {
		message := "Saved."
		if p.Done != nil {
			message = *p.Done
		}
		return c.Redirect(path, "ok", message)
	}
	if err != nil && !p.F.Absorb(err) {
		return err
	}
	return c.RenderInvalid("form", p.Title, p)
}

// formFault turns the errors of a small form into one message.
func formFault(f *web.Form) error {
	msgs := make([]string, 0, len(f.Errors))
	for _, m := range f.Errors {
		msgs = append(msgs, m)
	}
	sort.Strings(msgs)
	return fault.Invalid("", "%s", strings.Join(msgs, " "))
}

// act runs a panel or button of the record in the address. back may contain
// %d for that record.
func act(c *web.Ctx, fields []field, back, message string, do func(id int64, r reader) error) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	err = do(id, newReader(f, fields))
	if !f.OK() {
		return formFault(f)
	}
	if err != nil {
		return err
	}
	if strings.Contains(back, "%d") {
		back = fmt.Sprintf(back, id)
	}
	return c.Redirect(back, "ok", message)
}

// checked returns the error of the form first, so that nothing is stored from
// values that were not accepted.
func (r reader) checked(store func() error) error {
	if !r.f.OK() {
		return nil // act and run report the errors of the form
	}
	return store()
}

func optionalID(c *web.Ctx) (int64, error) {
	if c.R.PathValue("id") == "" {
		return 0, nil
	}
	return c.PathID()
}

func queryID(c *web.Ctx, name string) int64 {
	id, err := strconv.ParseInt(c.Query(name), 10, 64)
	if err != nil {
		return 0
	}
	return id
}

func opts(list [][2]string) []web.Option {
	out := make([]web.Option, 0, len(list))
	for _, x := range list {
		out = append(out, web.Option{Value: x[0], Label: x[1]})
	}
	return out
}

func path(format string, id int64) string { return fmt.Sprintf(format, id) }

// period reads the filter fields from and to; both days are included.
func period(c *web.Ctx, days int) (f *web.Form, from, to domain.Day, err error) {
	f = web.NewForm(map[string]string{"from": c.Query("from"), "to": c.Query("to")})
	if f.Get("from") == "" {
		f.Values.Set("from", string(domain.Today().Add(1-days)))
	}
	if f.Get("to") == "" {
		f.Values.Set("to", string(domain.Today()))
	}
	from, to = domain.DayOf(f.Date("from", "From", true)), domain.DayOf(f.Date("to", "To", true))
	if f.OK() && to < from {
		f.Fail("to", "The end date is before the start date.")
	}
	if !f.OK() {
		return f, from, to, formFault(f)
	}
	return f, from, to, nil
}

var periodFields = []field{{Name: "from", Label: "From", Kind: "date"}, {Name: "to", Label: "To (included)", Kind: "date"}}

// upload returns the text of the file field, or of the text field when no
// file was chosen.
func upload(c *web.Ctx, f *web.Form) string {
	if raw, err := c.Upload("file"); err == nil && len(raw) > 0 {
		return string(raw)
	}
	return f.Get("text")
}

// csvRows reads CSV with a header line, comma or semicolon, and columns in
// any order. Each row is a map from column to value.
func csvRows(text string, need ...string) ([]map[string]string, error) {
	// Files from old systems may end lines with a carriage return alone.
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(text, "\ufeff"))
	if strings.TrimSpace(text) == "" {
		return nil, fault.Invalid("text", "Choose a file or paste the lines.")
	}
	r := csv.NewReader(strings.NewReader(text))
	r.TrimLeadingSpace, r.FieldsPerRecord = true, -1
	if first, _, _ := strings.Cut(text, "\n"); strings.Count(first, ";") > strings.Count(first, ",") {
		r.Comma = ';'
	}
	head, err := r.Read()
	if err != nil {
		return nil, fault.Invalid("text", "The header line cannot be read: %v", err)
	}
	at := map[string]int{}
	for i, name := range head {
		at[strings.ToLower(strings.TrimSpace(name))] = i
	}
	for _, n := range need {
		if _, ok := at[n]; !ok {
			return nil, fault.Invalid("text", "The first line must name the columns %s. %q is missing.", strings.Join(need, ", "), n)
		}
	}
	var out []map[string]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fault.Invalid("text", "The file cannot be read: %v", err)
		}
		row := map[string]string{}
		for name, i := range at {
			if i < len(rec) {
				row[name] = strings.TrimSpace(rec[i])
			}
			if len([]rune(row[name])) > 200 {
				return nil, fault.Invalid("text", "Row %d: %s is longer than 200 characters.", len(out)+1, name)
			}
		}
		if out = append(out, row); len(out) > 5000 {
			return nil, fault.Invalid("text", "Import at most 5000 rows at once.")
		}
	}
	if len(out) == 0 {
		return nil, fault.Invalid("text", "The file has no rows below the header.")
	}
	return out, nil
}

// readDay reads a date of an import.
func readDay(s string) (domain.Day, error) {
	if s == "" {
		return "", nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, time.Local)
	return domain.DayOf(t), err
}
