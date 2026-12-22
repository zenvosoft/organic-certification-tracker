// Package handlers connects HTTP routes to the organic records.
package handlers

import (
	"fmt"
	"strconv"

	"zenvosoft.com/organic-certification-tracker/internal/domain"
	"zenvosoft.com/organic-certification-tracker/internal/platform/auth"
	"zenvosoft.com/organic-certification-tracker/internal/platform/web"
)

type handler struct{ svc *domain.Service }

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	h := &handler{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, h.board)

	app.Page("GET /operators", auth.Viewer, shown(h.operatorList))
	app.Page("GET /operators.csv", auth.Viewer, exported("operators.csv", h.operatorList))
	app.Page("GET /operators/new", auth.Operator, h.operatorEdit)
	app.Page("POST /operators/new", auth.Operator, h.operatorEdit)
	app.Page("GET /operators/{id}", auth.Viewer, h.operatorShow)
	app.Page("GET /operators/{id}/edit", auth.Supervisor, h.operatorEdit)
	app.Page("POST /operators/{id}/edit", auth.Supervisor, h.operatorEdit)

	app.Page("GET /certificates", auth.Viewer, shown(h.certList))
	app.Page("GET /certificates.csv", auth.Viewer, exported("certificates.csv", h.certList))
	app.Page("GET /certificates/new", auth.Operator, h.certNew)
	app.Page("POST /certificates/new", auth.Operator, h.certNew)
	app.Page("GET /certificates/{id}", auth.Viewer, h.certShow)
	app.Page("POST /certificates/{id}/product", auth.Operator, h.certItem)
	app.Page("POST /certificates/{id}/file", auth.Operator, h.certFile)
	app.Page("POST /certificates/{id}/verify", auth.Supervisor, h.certVerify)
	app.Page("POST /certificates/{id}/withdraw", auth.Supervisor, h.certWithdraw)
	app.Page("GET /files/{id}", auth.Viewer, h.file)

	app.Page("GET /fields", auth.Viewer, shown(h.fieldList))
	app.Page("GET /fields.csv", auth.Viewer, exported("fields.csv", h.fieldList))
	app.Page("GET /fields/new", auth.Operator, h.fieldEdit)
	app.Page("POST /fields/new", auth.Operator, h.fieldEdit)
	app.Page("GET /fields/import", auth.Operator, h.fieldImport)
	app.Page("POST /fields/import", auth.Operator, h.fieldImport)
	app.Page("GET /fields/{id}", auth.Viewer, h.fieldShow)
	app.Page("GET /fields/{id}/edit", auth.Supervisor, h.fieldEdit)
	app.Page("POST /fields/{id}/edit", auth.Supervisor, h.fieldEdit)
	app.Page("GET /fields/{id}/use", auth.Operator, h.fieldUse)
	app.Page("POST /fields/{id}/use", auth.Operator, h.fieldUse)
	app.Page("GET /fields/{id}/sow", auth.Operator, h.fieldSow)
	app.Page("POST /fields/{id}/sow", auth.Operator, h.fieldSow)
	app.Page("GET /crops/{id}/harvest", auth.Operator, h.harvest)
	app.Page("POST /crops/{id}/harvest", auth.Operator, h.harvest)
	app.Page("GET /crops/{id}/end", auth.Operator, h.cropEnd)
	app.Page("POST /crops/{id}/end", auth.Operator, h.cropEnd)
	app.Page("GET /yields", auth.Viewer, shown(h.yields))
	app.Page("GET /yields.csv", auth.Viewer, exported("yields.csv", h.yields))

	app.Page("GET /lots", auth.Viewer, shown(h.lotList))
	app.Page("GET /lots.csv", auth.Viewer, exported("lots.csv", h.lotList))
	app.Page("GET /lots/new", auth.Operator, h.lotBuy)
	app.Page("POST /lots/new", auth.Operator, h.lotBuy)
	app.Page("GET /lots/process", auth.Operator, h.process)
	app.Page("POST /lots/process", auth.Operator, h.process)
	app.Page("GET /lots/{id}", auth.Viewer, h.lotShow)
	app.Page("POST /lots/{id}/sell", auth.Operator, h.lotSell)
	app.Page("POST /lots/{id}/loss", auth.Operator, h.lotLoss)
	app.Page("POST /lots/{id}/tc", auth.Operator, h.lotTC)
	app.Page("POST /lots/{id}/release", auth.Supervisor, h.lotRelease)
	app.Page("POST /lots/{id}/downgrade", auth.Supervisor, h.lotDowngrade)
	app.Page("GET /sales", auth.Viewer, shown(h.saleList))
	app.Page("GET /sales.csv", auth.Viewer, exported("sales.csv", h.saleList))
	app.Page("POST /sales/{id}/told", auth.Operator, h.saleTold)
	app.Page("GET /balance", auth.Viewer, shown(h.balance))
	app.Page("GET /balance.csv", auth.Viewer, exported("mass-balance.csv", h.balance))

	app.Page("GET /inspections", auth.Viewer, shown(h.inspectionList))
	app.Page("GET /inspections.csv", auth.Viewer, exported("inspections.csv", h.inspectionList))
	app.Page("GET /inspections/new", auth.Operator, h.inspectionNew)
	app.Page("POST /inspections/new", auth.Operator, h.inspectionNew)
	app.Page("GET /inspections/{id}", auth.Viewer, h.inspectionShow)
	app.Page("POST /inspections/{id}/fix", auth.Operator, h.inspectionFix)
	app.Page("POST /inspections/{id}/close", auth.Supervisor, h.inspectionClose)

	app.Page("GET /products", auth.Viewer, shown(h.productList))
	app.Page("GET /products.csv", auth.Viewer, exported("products.csv", h.productList))
	app.Page("GET /products/new", auth.Operator, h.productEdit)
	app.Page("POST /products/new", auth.Operator, h.productEdit)
	app.Page("GET /products/{id}/edit", auth.Supervisor, h.productEdit)
	app.Page("POST /products/{id}/edit", auth.Supervisor, h.productEdit)
	app.Page("GET /inputs", auth.Viewer, shown(h.inputList))
	app.Page("GET /inputs.csv", auth.Viewer, exported("inputs.csv", h.inputList))
	app.Page("GET /inputs/new", auth.Supervisor, h.inputEdit)
	app.Page("POST /inputs/new", auth.Supervisor, h.inputEdit)
	app.Page("GET /inputs/{id}/edit", auth.Supervisor, h.inputEdit)
	app.Page("POST /inputs/{id}/edit", auth.Supervisor, h.inputEdit)
	app.Page("GET /standards", auth.Viewer, shown(h.standardList))
	app.Page("GET /standards.csv", auth.Viewer, exported("standards.csv", h.standardList))
	app.Page("GET /standards/examples", auth.Supervisor, h.standardLoad)
	app.Page("POST /standards/examples", auth.Supervisor, h.standardLoad)
	app.Page("GET /standards/new", auth.Supervisor, h.standardEdit)
	app.Page("POST /standards/new", auth.Supervisor, h.standardEdit)
	app.Page("GET /standards/{id}/edit", auth.Supervisor, h.standardEdit)
	app.Page("POST /standards/{id}/edit", auth.Supervisor, h.standardEdit)
	app.Page("GET /settings", auth.Supervisor, h.settings)
	app.Page("POST /settings", auth.Supervisor, h.settings)

	h.registerAPI(app)
}

func (h *handler) board(c *web.Ctx) error {
	b, err := h.svc.Board()
	if err != nil {
		return err
	}
	var tables []table
	add := func(t table) {
		if len(t.Rows) > 0 {
			tables = append(tables, t)
		}
	}
	t := newTable("Customers to inform", "", "Customer", "Delivery note", "Lot", "Sold as", "Problem")
	t.Hint = "These goods were sold with a claim that is in doubt now. Open the lot and record how the customer was told."
	for _, r := range b.Tell {
		problem := r.Row.Lot.Problem
		if !r.Row.Lot.Blocked {
			problem = "Downgraded: " + r.Row.Lot.Decision
		}
		t.add(txt(r.Move.Customer), txt(r.Move.Document), to(r.Row.Lot.Code, path("/lots/%d", r.Row.Lot.ID)), claimCell(r.Move.Claim), txt(problem))
	}
	add(t)
	t = newTable("Blocked lots", "", "Lot", "Product", "#Left, kg", "Problem")
	for _, r := range b.Blocked {
		t.add(to(r.Lot.Code, path("/lots/%d", r.Lot.ID)), txt(r.Commodity.Label()), number(r.Left), txt(r.Lot.Problem))
	}
	add(t)
	t = newTable("Without a valid certificate today", "", "Farm or supplier", "Problem")
	for _, r := range b.Bad {
		t.add(to(r.Operator.Label(), path("/operators/%d", r.Operator.ID)), txt(r.Problem))
	}
	add(t)
	t = newTable(fmt.Sprintf("Certificates that end within %d days", b.Settings.WarnDays), "", "Farm or supplier", "Covered until", "#Days left")
	for _, r := range b.Ending {
		t.add(to(r.Operator.Label(), path("/operators/%d", r.Operator.ID)), day(r.Until), count(domain.Today().DaysUntil(r.Until)))
	}
	add(t)
	t = newTable("Certificates to verify", "", "Certificate", "Holder", "Entered by")
	for _, r := range b.Unverified {
		t.add(to(r.Certificate.Number, path("/certificates/%d", r.Certificate.ID)), txt(r.Operator.Label()), txt(r.Certificate.EnteredBy))
	}
	add(t)
	t = newTable("Problems with inputs in the last 12 months", "", "Day", "Field", "Input", "Problem")
	for _, r := range b.Problems {
		t.add(day(r.Use.Application.Day), to(r.Operator.Code+" "+r.Field.Code, path("/fields/%d", r.Field.ID)), txt(r.Use.Input.Name), txt(r.Use.Application.Problem))
	}
	add(t)
	t = newTable("Deviations to correct", "", "Farm", "Deviation", "Due", "State")
	for _, r := range b.Deviations {
		t.add(to(r.Operator.Label(), path("/inspections/%d", r.Inspection.ID)), txt(r.Inspection.Text), day(r.Inspection.Due), inspectionStatus(r.Inspection))
	}
	add(t)
	t = newTable("Farm inspections due within 30 days", "", "Farm", "Last inspection", "Next by")
	for _, r := range b.Due {
		t.add(to(r.Operator.Label(), path("/operators/%d", r.Operator.ID)), day(r.LastSeen), day(r.NextSeen))
	}
	add(t)
	t = newTable("The same crop grows in different states", "", "Farm", "Crops")
	t.Hint = "Parallel production needs a clear separation, and many standards limit it to varieties that can be told apart."
	for _, r := range b.Parallel {
		t.add(to(r.Operator.Label(), path("/operators/%d", r.Operator.ID)), txt(join(r.Parallel)))
	}
	add(t)
	t = newTable("Fields that finish conversion within 180 days", "", "Field", "Farm", "#Area, ha", "Annual crops from")
	for _, r := range b.Turning {
		t.add(to(r.Field.Code+" "+r.Field.Name, path("/fields/%d", r.Field.ID)), txt(r.Operator.Label()), number(r.Field.Area), day(r.AnnualFrom))
	}
	add(t)
	return c.Render("dashboard", "Overview", struct {
		domain.Board
		Tables []table
	}{b, tables})
}

var settingFields = []field{
	{Name: "organisation", Label: "Organisation", Kind: "text"},
	{Name: "warn_days", Label: "Warn before a certificate ends, days", Kind: "number", Req: true},
	{Name: "inspection_months", Label: "Inspect every farm after, months", Kind: "number", Req: true},
	{Name: "manure_n", Label: "Nitrogen from manure, kg per hectare and year", Kind: "number", Req: true, Hint: "170 in Regulation (EU) 2018/848, there as the mean over the land of the farm."},
	{Name: "organic_share", Label: "Organic share for the word organic, %", Kind: "number", Req: true, Hint: "Of the agricultural ingredients by weight, without water and salt."},
	{Name: "second_person", Label: "Nobody confirms their own work", Kind: "check"},
}

func whole(i int64) string { return strconv.FormatInt(i, 10) }

func (h *handler) settings(c *web.Ctx) error {
	v, err := h.svc.Settings()
	if err != nil {
		return err
	}
	return run(c, form{Title: "Rules", Fields: settingFields, Intro: "Compare these values with the present text of your standard and ask your control body."},
		map[string]string{"organisation": v.Organisation, "warn_days": whole(v.WarnDays), "inspection_months": whole(v.InspectionMonths), "manure_n": web.FormatFloat(v.ManureN),
			"organic_share": web.FormatFloat(v.OrganicShare), "second_person": web.Checked(v.SecondPerson)},
		func(r reader) (string, error) {
			v := domain.Settings{Organisation: r.text("organisation"), WarnDays: r.whole("warn_days", 1, 365), InspectionMonths: r.whole("inspection_months", 1, 60),
				ManureN: r.num("manure_n", 1, 1000), OrganicShare: r.num("organic_share", 50, 100), SecondPerson: r.yes("second_person")}
			return "/settings", r.checked(func() error { return h.svc.SaveSettings(c.Actor(), v) })
		})
}

var productFields = []field{
	{Name: "code", Label: "Code", Kind: "text", Req: true, Max: 30},
	{Name: "name", Label: "Name", Kind: "text", Req: true},
	{Name: "crop", Label: "Grown on fields", Kind: "check"},
	{Name: "perennial", Label: "Perennial crop, such as trees and vines", Kind: "check"},
	{Name: "max_yield", Label: "Highest plausible yield, kg per hectare", Kind: "number", Hint: "A larger harvest blocks the lot. Leave empty to skip the check."},
	{Name: "active", Label: "In use", Kind: "check"},
}

func yesNo(v bool) cell {
	if v {
		return txt("Yes")
	}
	return txt("No")
}

func inUse(v bool) cell {
	if v {
		return mark("good", "In use")
	}
	return mark("muted", "Not in use")
}

func (h *handler) productList(c *web.Ctx) (listing, error) {
	l := listing{Title: "Crops and products", Fields: []field{{Name: "q", Label: "Search", Kind: "search"}}, Table: newTable("", "Nothing found.", "Code", "Name", "Crop", "Perennial", "#Highest yield, kg/ha", "State")}
	if c.User.Can("operator") {
		l.Links = []link{{"Add", "/products/new", true}}
	}
	list, err := h.svc.Commodities()
	for _, x := range list {
		if !domain.Has(x.Label(), c.Query("q")) {
			continue
		}
		code, yield := txt(x.Code), number(x.MaxYield)
		if c.User.Can("supervisor") {
			code = to(x.Code, path("/products/%d/edit", x.ID))
		}
		if x.MaxYield == 0 {
			yield = cell{Num: true}
		}
		l.Table.add(code, txt(x.Name), yesNo(x.Crop), yesNo(x.Perennial), yield, inUse(x.Active))
	}
	return l, err
}

func (h *handler) productEdit(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	x, title := domain.Commodity{Crop: true, Active: true}, "Add a crop or product"
	if id != 0 {
		if x, err = h.svc.Commodity(id); err != nil {
			return err
		}
		title = "Edit " + x.Label()
	}
	yield := ""
	if x.MaxYield > 0 {
		yield = web.FormatFloat(x.MaxYield)
	}
	return run(c, form{Title: title, Fields: productFields, Cancel: "/products"},
		map[string]string{"code": x.Code, "name": x.Name, "crop": web.Checked(x.Crop), "perennial": web.Checked(x.Perennial), "max_yield": yield, "active": web.Checked(x.Active)},
		func(r reader) (string, error) {
			x.Code, x.Name, x.Crop, x.Perennial, x.Active, x.MaxYield = r.text("code"), r.text("name"), r.yes("crop"), r.yes("perennial"), r.yes("active"), r.num("max_yield", 0, 1e6)
			return "/products", r.checked(func() error { _, err := h.svc.SaveCommodity(c.Actor(), x); return err })
		})
}

var inputFields = []field{
	{Name: "code", Label: "Code", Kind: "text", Req: true, Max: 30},
	{Name: "name", Label: "Name", Kind: "text", Req: true},
	{Name: "kind", Label: "Kind", Kind: "select", Req: true, Options: opts(domain.InputKinds)},
	{Name: "status", Label: "May be used", Kind: "select", Req: true, Options: opts(domain.InputStates)},
	{Name: "basis", Label: "Found in", Kind: "text", Req: true, Hint: "List or annex, with its date."},
	{Name: "nitrogen", Label: "Nitrogen, % of the weight", Kind: "number", Hint: "Required for manure."},
	{Name: "active", Label: "In use", Kind: "check"},
}

func inputStatus(s string) cell {
	kind := map[string]string{domain.InputAllowed: "good", domain.InputRestricted: "warn", domain.InputProhibited: "bad"}[s]
	return mark(kind, domain.Word(domain.InputStates, s))
}

func (h *handler) inputList(c *web.Ctx) (listing, error) {
	l := listing{Title: "Inputs", Fields: []field{{Name: "q", Label: "Search", Kind: "search"}, {Name: "status", Label: "May be used", Kind: "select", Options: opts(domain.InputStates)}},
		Intro: "Fertilisers, soil improvers and plant protection. A change here does not touch what was recorded before.",
		Table: newTable("", "No inputs found.", "Code", "Name", "Kind", "May be used", "Found in", "#Nitrogen, %", "State")}
	if c.User.Can("supervisor") {
		l.Links = []link{{"Add an input", "/inputs/new", true}}
	}
	list, err := h.svc.Inputs()
	for _, x := range list {
		if s := c.Query("status"); !domain.Has(x.Label(), c.Query("q")) || s != "" && s != x.Status {
			continue
		}
		code := txt(x.Code)
		if c.User.Can("supervisor") {
			code = to(x.Code, path("/inputs/%d/edit", x.ID))
		}
		l.Table.add(code, txt(x.Name), txt(domain.Word(domain.InputKinds, x.Kind)), inputStatus(x.Status), txt(x.Basis), number(x.Nitrogen), inUse(x.Active))
	}
	return l, err
}

func (h *handler) inputEdit(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	x, title := domain.Input{Active: true}, "Add an input"
	if id != 0 {
		if x, err = h.svc.Input(id); err != nil {
			return err
		}
		title = "Edit " + x.Label()
	}
	return run(c, form{Title: title, Fields: inputFields, Cancel: "/inputs"},
		map[string]string{"code": x.Code, "name": x.Name, "kind": x.Kind, "status": x.Status, "basis": x.Basis, "nitrogen": web.FormatFloat(x.Nitrogen), "active": web.Checked(x.Active)},
		func(r reader) (string, error) {
			x.Code, x.Name, x.Kind, x.Status, x.Basis, x.Nitrogen, x.Active = r.text("code"), r.text("name"), r.choice("kind"), r.choice("status"), r.text("basis"), r.num("nitrogen", 0, 100), r.yes("active")
			return "/inputs", r.checked(func() error { _, err := h.svc.SaveInput(c.Actor(), x); return err })
		})
}

var standardFields = []field{
	{Name: "code", Label: "Code", Kind: "text", Req: true, Max: 20},
	{Name: "name", Label: "Name", Kind: "text", Req: true},
	{Name: "annual_months", Label: "Conversion for annual crops, months", Kind: "number", Req: true},
	{Name: "before_sowing", Label: "This time must be over before sowing", Kind: "check", Hint: "Otherwise it must be over before the harvest."},
	{Name: "perennial_months", Label: "Conversion for perennial crops, months before harvest", Kind: "number", Req: true},
	{Name: "in_conversion", Label: "Claim \"in conversion\" after, months", Kind: "number", Req: true, Hint: "0 when the standard does not know this claim."},
	{Name: "basis", Label: "Found in", Kind: "text", Req: true, Hint: "Law or document, with the date of the text you read."},
	{Name: "active", Label: "In use", Kind: "check"},
}

func (h *handler) standardList(c *web.Ctx) (listing, error) {
	l := listing{Title: "Standards", Intro: "How long land is in conversion before its harvest is organic.", Table: newTable("", "No standards yet.", "Code", "Name", "#Annual crops, months", "Counted until", "#Perennial crops, months", "#In conversion after, months", "Found in", "State")}
	list, err := h.svc.Standards()
	if c.User.Can("supervisor") {
		l.Links = []link{{"Add a standard", "/standards/new", true}}
		if len(list) == 0 {
			l.Links = append(l.Links, link{"Load examples", "/standards/examples", false})
		}
	}
	for _, x := range list {
		code, until, conv := txt(x.Code), "Harvest", cell{Text: "never", Num: true}
		if c.User.Can("supervisor") {
			code = to(x.Code, path("/standards/%d/edit", x.ID))
		}
		if x.BeforeSowing {
			until = "Sowing"
		}
		if x.InConversion > 0 {
			conv = count(int(x.InConversion))
		}
		l.Table.add(code, txt(x.Name), count(int(x.AnnualMonths)), txt(until), count(int(x.PerennialMonths)), conv, txt(x.Basis), inUse(x.Active))
	}
	return l, err
}

func (h *handler) standardLoad(c *web.Ctx) error {
	return run(c, form{Title: "Load two example standards", Button: "Load", Cancel: "/standards",
		Intro: "Adds the usual conversion times of the European Union (24 months before sowing, 36 months for perennial crops, in conversion after 12 months) and of the United States (36 months before harvest). They are a starting point: compare them with the present text of the law before you rely on them."},
		nil, func(r reader) (string, error) { return "/standards", h.svc.LoadStandards(c.Actor()) })
}

func (h *handler) standardEdit(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	x, title := domain.Standard{Active: true}, "Add a standard"
	v := map[string]string{"active": "on"}
	if id != 0 {
		if x, err = h.svc.Standard(id); err != nil {
			return err
		}
		title = "Edit " + x.Code
		v = map[string]string{"code": x.Code, "name": x.Name, "annual_months": whole(x.AnnualMonths), "before_sowing": web.Checked(x.BeforeSowing), "perennial_months": whole(x.PerennialMonths),
			"in_conversion": whole(x.InConversion), "basis": x.Basis, "active": web.Checked(x.Active)}
	}
	return run(c, form{Title: title, Fields: standardFields, Cancel: "/standards", Intro: "Lots that exist keep their state. Fields are judged by the new values at once."}, v,
		func(r reader) (string, error) {
			x.Code, x.Name, x.AnnualMonths, x.BeforeSowing, x.PerennialMonths = r.text("code"), r.text("name"), r.whole("annual_months", 0, 120), r.yes("before_sowing"), r.whole("perennial_months", 0, 120)
			x.InConversion, x.Basis, x.Active = r.whole("in_conversion", 0, 120), r.text("basis"), r.yes("active")
			return "/standards", r.checked(func() error { _, err := h.svc.SaveStandard(c.Actor(), x); return err })
		})
}
