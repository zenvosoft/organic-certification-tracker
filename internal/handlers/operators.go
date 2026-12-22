package handlers

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"zenvosoft.com/organic-certification-tracker/internal/domain"
	"zenvosoft.com/organic-certification-tracker/internal/platform/fault"
	"zenvosoft.com/organic-certification-tracker/internal/platform/web"
)

func join(list []string) string { return strings.Join(list, ", ") }

func claimCell(s string) cell {
	kind := map[string]string{domain.Organic: "good", domain.Conversion: "warn", domain.Conventional: "muted"}[s]
	return mark(kind, domain.Word(domain.Claims, s))
}

func proofCell(r domain.OperatorRow) cell {
	if r.Problem != "" {
		return mark("bad", "Not covered").sub(r.Problem)
	}
	return mark("good", "Covered").sub("until " + r.Until.String())
}

// operators offers the active farms and suppliers that keep allows.
func (h *handler) operators(keep func(domain.Operator) bool) ([]web.Option, error) {
	list, err := h.svc.Operators()
	var out []web.Option
	for _, r := range list {
		if r.Operator.Active && keep(r.Operator) {
			out = append(out, web.Option{Value: web.IDString(r.Operator.ID), Label: r.Operator.Label()})
		}
	}
	return out, err
}

func (h *handler) commodities(keep func(domain.Commodity) bool) ([]web.Option, error) {
	list, err := h.svc.Commodities()
	var out []web.Option
	for _, x := range list {
		if x.Active && keep(x) {
			out = append(out, web.Option{Value: web.IDString(x.ID), Label: x.Label()})
		}
	}
	return out, err
}

func (h *handler) standards() ([]web.Option, error) {
	list, err := h.svc.Standards()
	var out []web.Option
	for _, x := range list {
		if x.Active {
			out = append(out, web.Option{Value: web.IDString(x.ID), Label: x.Code + " " + x.Name})
		}
	}
	return out, err
}

func anyOperator(domain.Operator) bool   { return true }
func isFarm(o domain.Operator) bool      { return o.Kind != "supplier" }
func sells(o domain.Operator) bool       { return o.Kind != "own" }
func anyCommodity(domain.Commodity) bool { return true }
func isCrop(x domain.Commodity) bool     { return x.Crop }

func (h *handler) operatorList(c *web.Ctx) (listing, error) {
	l := listing{Title: "Farms and suppliers", Fields: []field{{Name: "q", Label: "Search", Kind: "search"}, {Name: "kind", Label: "Kind", Kind: "select", Options: opts(domain.OperatorKinds)}},
		Table: newTable("", "Nobody found.", "Code", "Name", "Kind", "Country", "Certificate today", "#Fields", "#Area, ha", "State")}
	if c.User.Can("operator") {
		l.Links = []link{{"Add", "/operators/new", true}}
	}
	list, err := h.svc.Operators()
	for _, r := range list {
		o := r.Operator
		if k := c.Query("kind"); !domain.Has(o.Label()+" "+o.Country, c.Query("q")) || k != "" && k != o.Kind {
			continue
		}
		l.Table.add(to(o.Code, path("/operators/%d", o.ID)), txt(o.Name), txt(domain.Word(domain.OperatorKinds, o.Kind)), txt(o.Country), proofCell(r), count(r.Fields), number(r.Area), inUse(o.Active))
	}
	return l, err
}

var operatorFields = []field{
	{Name: "code", Label: "Code", Kind: "text", Req: true, Max: 30},
	{Name: "name", Label: "Name", Kind: "text", Req: true},
	{Name: "kind", Label: "Kind", Kind: "select", Req: true, Options: opts(domain.OperatorKinds)},
	{Name: "country", Label: "Country", Kind: "text"},
	{Name: "contact", Label: "Contact", Kind: "text"},
	{Name: "need_tc", Label: "Every delivery needs a transaction or import certificate", Kind: "check", Hint: "For example a certificate of inspection for imports into the EU."},
	{Name: "active", Label: "In use", Kind: "check"},
}

func (h *handler) operatorEdit(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	o, title, cancel := domain.Operator{Active: true}, "Add a farm or supplier", "/operators"
	if id != 0 {
		r, err := h.svc.Operator(id)
		if err != nil {
			return err
		}
		o, title, cancel = r.Operator, "Edit "+r.Operator.Label(), path("/operators/%d", id)
	}
	return run(c, form{Title: title, Fields: operatorFields, Cancel: cancel},
		map[string]string{"code": o.Code, "name": o.Name, "kind": o.Kind, "country": o.Country, "contact": o.Contact, "need_tc": web.Checked(o.NeedTC), "active": web.Checked(o.Active)},
		func(r reader) (next string, err error) {
			o.Code, o.Name, o.Kind, o.Country, o.Contact, o.NeedTC, o.Active = r.text("code"), r.text("name"), r.choice("kind"), r.text("country"), r.text("contact"), r.yes("need_tc"), r.yes("active")
			err = r.checked(func() error {
				id, err := h.svc.SaveOperator(c.Actor(), o)
				next = path("/operators/%d", id)
				return err
			})
			return next, err
		})
}

func certStatus(r domain.CertRow) cell {
	c := r.Certificate
	switch {
	case c.Status == domain.CertEntered:
		return mark("warn", "To verify")
	case c.Status == domain.CertRefused:
		return mark("bad", "Refused")
	case c.Status == domain.CertWithdrawn:
		return mark("bad", "Withdrawn")
	case r.Problem != "":
		return mark("muted", "Not valid today")
	}
	return mark("good", "Valid")
}

func (h *handler) certTable(title string, list []domain.CertRow, keep func(domain.CertRow) bool, holder bool) table {
	t := newTable(title, "No certificates.", "Number", "Control body", "Standard", "From", "To", "Products", "State")
	if holder {
		t = newTable(title, "No certificates.", "Number", "Holder", "Control body", "Standard", "From", "To", "Products", "State")
	}
	for _, r := range list {
		if !keep(r) {
			continue
		}
		var names []string
		for _, i := range r.Items {
			names = append(names, i.Commodity.Name)
		}
		x := r.Certificate
		row := []cell{to(x.Number, path("/certificates/%d", x.ID))}
		if holder {
			row = append(row, txt(r.Operator.Label()))
		}
		t.add(append(row, txt(x.Body), txt(r.Standard.Code), day(x.Issued), day(x.Expires), txt(join(names)), certStatus(r))...)
	}
	return t
}

func (h *handler) operatorShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	r, err := h.svc.Operator(id)
	if err != nil {
		return err
	}
	certs, err := h.svc.Certificates()
	if err != nil {
		return err
	}
	o := r.Operator
	p := record{Title: o.Label(), Sub: domain.Word(domain.OperatorKinds, o.Kind), Status: inUse(o.Active), History: h.svc.History("operator", id),
		Facts: []fact{{"Certificate today", proofCell(r)}, {"Country", txt(o.Country)}, {"Contact", txt(o.Contact)}, {"Transaction certificate for every delivery", yesNo(o.NeedTC)}}}
	if c.User.Can("operator") {
		p.Links = append(p.Links, link{"Enter a certificate", path("/certificates/new?operator=%d", id), true})
		if o.Kind != "supplier" {
			p.Links = append(p.Links, link{"Add a field", path("/fields/new?operator=%d", id), false}, link{"Record an inspection", path("/inspections/new?operator=%d", id), false})
		}
	}
	if c.User.Can("supervisor") {
		p.Links = append(p.Links, link{"Edit", path("/operators/%d/edit", id), false})
	}
	p.Tables = []table{h.certTable("Certificates", certs, func(x domain.CertRow) bool { return x.Certificate.OperatorID == id }, false)}
	if o.Kind != "supplier" {
		fields, err := h.svc.Fields(id)
		if err != nil {
			return err
		}
		p.Facts = append(p.Facts, fact{"Fields", txt(fmt.Sprintf("%d with %s ha", r.Fields, web.FormatFloat(r.Area)))}, fact{"Last inspection", day(r.LastSeen)}, fact{"Next inspection by", day(r.NextSeen)})
		for _, x := range r.Parallel {
			p.Notices = append(p.Notices, notice{"warn", x + " grows here in different states at the same time. Keep the harvests apart."})
		}
		p.Tables = append(p.Tables, fieldTable("Fields", fields, false))
	}
	return c.Render("record", o.Label(), p)
}

func (h *handler) certList(c *web.Ctx) (listing, error) {
	states := []web.Option{{Value: "valid", Label: "Valid"}, {Value: "entered", Label: "To verify"}, {Value: "ended", Label: "Not valid today"}}
	l := listing{Title: "Certificates", Fields: []field{{Name: "q", Label: "Search", Kind: "search"}, {Name: "state", Label: "State", Kind: "select", Options: states}}}
	if c.User.Can("operator") {
		l.Links = []link{{"Enter a certificate", "/certificates/new", true}}
	}
	list, err := h.svc.Certificates()
	l.Table = h.certTable("", list, func(r domain.CertRow) bool {
		s, x := c.Query("state"), r.Certificate
		return domain.Has(x.Number+" "+x.Body+" "+r.Operator.Label(), c.Query("q")) &&
			(s == "" || s == "valid" && r.Problem == "" || s == "entered" && x.Status == domain.CertEntered || s == "ended" && r.Problem != "" && x.Status != domain.CertEntered)
	}, true)
	return l, err
}

func (h *handler) certNew(c *web.Ctx) error {
	holders, err := h.operators(anyOperator)
	if err != nil {
		return err
	}
	standards, err := h.standards()
	if err != nil {
		return err
	}
	fields := []field{
		{Name: "operator", Label: "Holder", Kind: "select", Req: true, Options: holders},
		{Name: "number", Label: "Number", Kind: "text", Req: true, Max: 80},
		{Name: "body", Label: "Control body", Kind: "text", Req: true, Hint: "Name and code, for example DE-ÖKO-001."},
		{Name: "standard", Label: "Standard", Kind: "select", Req: true, Options: standards},
		{Name: "issued", Label: "Valid from", Kind: "date", Req: true},
		{Name: "expires", Label: "Valid to (included)", Kind: "date", Req: true, Hint: "Certificates without an end: enter the day by which you will check again."},
	}
	v := map[string]string{"operator": c.Query("operator")}
	message := "Now name the products of the certificate."
	return run(c, form{Title: "Enter a certificate", Fields: fields, Cancel: "/certificates", Done: &message}, v, func(r reader) (next string, err error) {
		x := domain.Certificate{OperatorID: r.id("operator"), Number: r.text("number"), Body: r.text("body"), StandardID: r.id("standard"), Issued: r.day("issued"), Expires: r.day("expires")}
		err = r.checked(func() error {
			id, err := h.svc.AddCertificate(c.Actor(), x)
			next = path("/certificates/%d", id)
			return err
		})
		return next, err
	})
}

var (
	verifyFields = []field{
		{Name: "result", Label: "Result", Kind: "select", Req: true, Options: []web.Option{{Value: "genuine", Label: "Genuine and as entered"}, {Value: "refused", Label: "Not confirmed"}}},
		{Name: "how", Label: "How it was checked", Kind: "text", Req: true, Hint: "For example the public register, with the day."},
	}
	withdrawFields = []field{{Name: "since", Label: "Not valid since", Kind: "date", Req: true}, {Name: "reason", Label: "Reason and source", Kind: "text", Req: true}}
	fileFields     = []field{{Name: "file", Label: "PDF, PNG or JPEG", Kind: "file", Req: true}}
)

func itemFields(products []web.Option) []field {
	return []field{{Name: "commodity", Label: "Product", Kind: "select", Req: true, Options: products},
		{Name: "claim", Label: "Certified as", Kind: "select", Options: opts(domain.Claims[:2]), Hint: "Choose nothing to take the product off."}}
}

func (h *handler) certShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	r, err := h.svc.Certificate(id)
	if err != nil {
		return err
	}
	x := r.Certificate
	p := record{Title: x.Number, Sub: "Certificate of " + r.Operator.Label(), Status: certStatus(r), History: h.svc.History("certificate", id),
		Links: []link{{"Holder", path("/operators/%d", r.Operator.ID), false}},
		Facts: []fact{{"Control body", txt(x.Body)}, {"Standard", txt(r.Standard.Code + " " + r.Standard.Name)}, {"Valid from", day(x.Issued)}, {"Valid to", day(x.Expires)}, {"Entered by", txt(x.EnteredBy)}}}
	if x.VerifiedBy != "" {
		p.Facts = append(p.Facts, fact{"Checked by", txt(x.VerifiedBy).sub(x.VerifiedHow)})
	}
	if x.Withdrawn != "" {
		p.Facts = append(p.Facts, fact{"Not valid since", day(x.Withdrawn).sub(x.Reason)})
	}
	if r.Problem != "" {
		p.Notices = append(p.Notices, notice{"warn", "It does not count today: " + r.Problem + "."})
	}
	items := newTable("Products", "No product is named yet. Add every product that the certificate names and that you buy or sell.", "Product", "Certified as")
	for _, i := range r.Items {
		items.add(txt(i.Commodity.Label()), claimCell(i.Item.Claim))
	}
	files := newTable("Files", "No scan is attached.", "File", "#Size, KB", "Added by")
	for _, a := range r.Files {
		files.add(to(a.Name, path("/files/%d", a.ID)), count((a.Size+1023)/1024), txt(a.By))
	}
	p.Tables = []table{items, lotTable("Lots that rest on this certificate", r.Lots), files}
	if c.User.Can("operator") && x.Status == domain.CertEntered {
		products, err := h.commodities(anyCommodity)
		if err != nil {
			return err
		}
		p.Panels = append(p.Panels, newPanel("Name a product", path("/certificates/%d/product", id), "Save", itemFields(products)...))
	}
	if c.User.Can("supervisor") && x.Status == domain.CertEntered {
		q := newPanel("Verify", path("/certificates/%d/verify", id), "Save the result", verifyFields...)
		q.Hint = "Compare number, holder, products and days with the register of the control body or authority, such as TRACES in the EU or the Organic Integrity Database in the USA."
		p.Panels = append(p.Panels, q)
	}
	if c.User.Can("operator") {
		q := newPanel("Attach a scan", path("/certificates/%d/file", id), "Attach", fileFields...)
		q.Multi = true
		p.Panels = append(p.Panels, q)
	}
	if c.User.Can("supervisor") && x.Status == domain.CertVerified {
		q := newPanel("Withdraw", path("/certificates/%d/withdraw", id), "Withdraw and block", withdrawFields...)
		q.Danger, q.Confirm = true, "Withdraw the certificate and block the lots that rest on it?"
		q.Hint = "When the control body has suspended or ended it early. Lots taken in since that day are blocked, with everything made from them."
		p.Panels = append(p.Panels, q)
	}
	return c.Render("record", x.Number, p)
}

func (h *handler) certItem(c *web.Ctx) error {
	products, err := h.commodities(anyCommodity)
	if err != nil {
		return err
	}
	return act(c, itemFields(products), "/certificates/%d", "Products updated.", func(id int64, r reader) error {
		x, claim := r.id("commodity"), r.choice("claim")
		return r.checked(func() error { return h.svc.SetCertItem(c.Actor(), id, x, claim) })
	})
}

func (h *handler) certVerify(c *web.Ctx) error {
	return act(c, verifyFields, "/certificates/%d", "Result saved.", func(id int64, r reader) error {
		result, how := r.choice("result"), r.text("how")
		return r.checked(func() error { return h.svc.VerifyCertificate(c.Actor(), id, result == "genuine", how) })
	})
}

func (h *handler) certWithdraw(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	r := newReader(c.Form(), withdrawFields)
	since, reason := r.day("since"), r.text("reason")
	if !r.f.OK() {
		return formFault(r.f)
	}
	n, err := h.svc.WithdrawCertificate(c.Actor(), id, since, reason)
	if err != nil {
		return err
	}
	return c.Redirect(path("/certificates/%d", id), "ok", "Certificate withdrawn. Lots blocked: "+strconv.Itoa(n)+".")
}

func (h *handler) certFile(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f, head, err := c.R.FormFile("file")
	if err != nil {
		return fault.Invalid("file", "Choose a file to attach.")
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	name := []rune(filepath.Base(head.Filename))
	if err := h.svc.Attach(c.Actor(), id, string(name[:min(len(name), 120)]), raw); err != nil {
		return err
	}
	return c.Redirect(path("/certificates/%d", id), "ok", "File attached.")
}

func (h *handler) file(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	a, raw, err := h.svc.File(id)
	if err != nil {
		return err
	}
	c.W.Header().Set("Content-Type", a.Type)
	c.W.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", a.Name))
	c.W.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	c.W.WriteHeader(http.StatusOK)
	_, err = c.W.Write(raw)
	return err
}

func inspectionStatus(i domain.Inspection) cell {
	switch {
	case i.Result == "ok":
		return mark("good", "No deviation")
	case i.ClosedBy != "":
		return mark("good", "Corrected")
	case i.FixBy != "":
		return mark("info", "To confirm")
	case i.Due < domain.Today():
		return mark("bad", "Overdue")
	}
	return mark("warn", "Open")
}

func (h *handler) inspectionList(c *web.Ctx) (listing, error) {
	l := listing{Title: "Inspections", Fields: []field{{Name: "q", Label: "Search", Kind: "search"}, {Name: "kind", Label: "Kind", Kind: "select", Options: opts(domain.InspectionKinds)}},
		Table: newTable("", "No inspections found.", "Day", "Farm or company", "Kind", "Inspector", "Result", "Due", "State")}
	if c.User.Can("operator") {
		l.Links = []link{{"Record an inspection", "/inspections/new", true}}
	}
	list, err := h.svc.Inspections()
	for _, r := range list {
		i := r.Inspection
		if k := c.Query("kind"); !domain.Has(r.Operator.Label()+" "+i.Inspector+" "+i.Text, c.Query("q")) || k != "" && k != i.Kind {
			continue
		}
		l.Table.add(to(i.Day.String(), path("/inspections/%d", i.ID)), txt(r.Operator.Label()), txt(domain.Word(domain.InspectionKinds, i.Kind)), txt(i.Inspector), txt(domain.Word(domain.InspectionResults, i.Result)), day(i.Due), inspectionStatus(i))
	}
	return l, err
}

func (h *handler) inspectionNew(c *web.Ctx) error {
	farms, err := h.operators(anyOperator)
	if err != nil {
		return err
	}
	fields := []field{
		{Name: "operator", Label: "Farm or company", Kind: "select", Req: true, Options: farms},
		{Name: "kind", Label: "Kind", Kind: "select", Req: true, Options: opts(domain.InspectionKinds)},
		{Name: "day", Label: "Day", Kind: "date", Req: true},
		{Name: "inspector", Label: "Inspector", Kind: "text", Req: true},
		{Name: "result", Label: "Result", Kind: "select", Req: true, Options: opts(domain.InspectionResults)},
		{Name: "due", Label: "Correct by", Kind: "date", Hint: "Only for a deviation."},
		{Name: "text", Label: "What was found", Kind: "area", Max: 2000},
	}
	return run(c, form{Title: "Record an inspection", Fields: fields, Cancel: "/inspections"}, map[string]string{"operator": c.Query("operator"), "day": string(domain.Today())}, func(r reader) (next string, err error) {
		i := domain.Inspection{OperatorID: r.id("operator"), Kind: r.choice("kind"), Day: r.day("day"), Inspector: r.text("inspector"), Result: r.choice("result"), Due: r.day("due"), Text: r.text("text")}
		err = r.checked(func() error {
			id, err := h.svc.AddInspection(c.Actor(), i)
			next = path("/inspections/%d", id)
			return err
		})
		return next, err
	})
}

var (
	fixFields   = []field{{Name: "fix", Label: "Cause and correction", Kind: "area", Req: true, Max: 2000}}
	closeFields = []field{{Name: "check", Label: "How the correction was checked", Kind: "text", Req: true}}
)

func (h *handler) inspectionShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	r, err := h.svc.Inspection(id)
	if err != nil {
		return err
	}
	i := r.Inspection
	p := record{Title: "Inspection of " + r.Operator.Name, Sub: domain.Word(domain.InspectionKinds, i.Kind), Status: inspectionStatus(i), History: h.svc.History("inspection", id),
		Links: []link{{"Farm", path("/operators/%d", r.Operator.ID), false}},
		Facts: []fact{{"Day", day(i.Day)}, {"Inspector", txt(i.Inspector)}, {"Result", txt(domain.Word(domain.InspectionResults, i.Result))}, {"Found", txt(i.Text)}}}
	if i.Result != "ok" {
		p.Facts = append(p.Facts, fact{"Correct by", day(i.Due)}, fact{"Correction", txt(i.Fix).sub(i.FixBy)}, fact{"Confirmed", txt(i.Check).sub(i.ClosedBy)})
	}
	if i.Open() && c.User.Can("operator") {
		p.Panels = append(p.Panels, newPanel("Correction", path("/inspections/%d/fix", id), "Save", fixFields...))
	}
	if i.Open() && i.FixBy != "" && c.User.Can("supervisor") {
		p.Panels = append(p.Panels, newPanel("Confirm the correction", path("/inspections/%d/close", id), "Confirm", closeFields...))
	}
	return c.Render("record", p.Title, p)
}

func (h *handler) inspectionFix(c *web.Ctx) error {
	return act(c, fixFields, "/inspections/%d", "Correction saved.", func(id int64, r reader) error {
		s := r.text("fix")
		return r.checked(func() error { return h.svc.FixInspection(c.Actor(), id, s) })
	})
}

func (h *handler) inspectionClose(c *web.Ctx) error {
	return act(c, closeFields, "/inspections/%d", "Correction confirmed.", func(id int64, r reader) error {
		s := r.text("check")
		return r.checked(func() error { return h.svc.CloseInspection(c.Actor(), id, s) })
	})
}
