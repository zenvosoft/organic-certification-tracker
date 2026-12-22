package handlers

import (
	"fmt"
	"math"
	"net/http"
	"sort"

	"zenvosoft.com/organic-certification-tracker/internal/domain"
	"zenvosoft.com/organic-certification-tracker/internal/platform/auth"
	"zenvosoft.com/organic-certification-tracker/internal/platform/fault"
	"zenvosoft.com/organic-certification-tracker/internal/platform/web"
)

func lotStatus(l domain.Lot) cell {
	if l.Blocked {
		return mark("bad", "Blocked")
	}
	return claimCell(l.Claim)
}

func lotTable(title string, list []domain.LotRow) table {
	t := newTable(title, "No lots.", "Lot", "Day", "Product", "Origin", "#Quantity, kg", "#Left, kg", "Claim", "State")
	for _, r := range list {
		origin := domain.Word(domain.LotKinds, r.Lot.Kind)
		if r.Operator.ID != 0 {
			origin += ", " + r.Operator.Name
		}
		state := mark("good", "Free")
		if r.Lot.Blocked {
			state = mark("bad", "Blocked")
		} else if r.Left <= 0 {
			state = mark("muted", "Used up")
		}
		t.add(to(r.Lot.Code, path("/lots/%d", r.Lot.ID)), day(r.Lot.Day), txt(r.Commodity.Label()), txt(origin), number(r.Lot.Quantity), number(r.Left), claimCell(r.Lot.Claim), state)
	}
	return t
}

func (h *handler) lotList(c *web.Ctx) (listing, error) {
	states := []web.Option{{Value: "blocked", Label: "Blocked"}, {Value: "stock", Label: "In stock"}}
	l := listing{Title: "Lots", Fields: []field{{Name: "q", Label: "Search", Kind: "search"}, {Name: "kind", Label: "Origin", Kind: "select", Options: opts(domain.LotKinds)}, {Name: "state", Label: "State", Kind: "select", Options: states}}}
	if c.User.Can("operator") {
		l.Links = []link{{"Receive goods", "/lots/new", true}, {"Record processing", "/lots/process", false}}
	}
	list, err := h.svc.Lots()
	var keep []domain.LotRow
	for _, r := range list {
		k, s := c.Query("kind"), c.Query("state")
		if domain.Has(r.Lot.Code+" "+r.Commodity.Label()+" "+r.Operator.Label()+" "+r.Lot.TC, c.Query("q")) && (k == "" || k == r.Lot.Kind) &&
			(s == "" || s == "blocked" && r.Lot.Blocked || s == "stock" && r.Left > 0) {
			keep = append(keep, r)
		}
	}
	l.Table = lotTable("", keep)
	return l, err
}

func lotMessage(l domain.Lot) string {
	switch {
	case l.Blocked:
		return "Lot " + l.Code + " is saved and blocked: " + l.Problem
	case l.Problem != "":
		return "Lot " + l.Code + " is saved. " + l.Problem
	}
	return "Lot " + l.Code + " is saved as: " + domain.Word(domain.Claims, l.Claim) + "."
}

func (h *handler) lotBuy(c *web.Ctx) error {
	suppliers, err := h.operators(sells)
	if err != nil {
		return err
	}
	products, err := h.commodities(anyCommodity)
	if err != nil {
		return err
	}
	fields := []field{
		{Name: "operator", Label: "Supplier", Kind: "select", Req: true, Options: suppliers},
		{Name: "commodity", Label: "Product", Kind: "select", Req: true, Options: products},
		{Name: "code", Label: "Lot number", Kind: "text", Req: true, Max: 60},
		{Name: "day", Label: "Received", Kind: "date", Req: true},
		{Name: "quantity", Label: "Quantity, kg", Kind: "number", Req: true},
		{Name: "claim", Label: "Claim on the delivery note", Kind: "select", Req: true, Options: opts(domain.Claims)},
		{Name: "tc", Label: "Transaction or import certificate", Kind: "text", Max: 80, Hint: "Number, for example of the certificate of inspection."},
	}
	message := ""
	return run(c, form{Title: "Receive goods", Fields: fields, Cancel: "/lots", Done: &message, Intro: "The claim is compared with the certificates of the supplier on that day. Without proof the lot is blocked."},
		map[string]string{"day": string(domain.Today()), "claim": domain.Organic}, func(r reader) (next string, err error) {
			l := domain.Lot{OperatorID: r.id("operator"), CommodityID: r.id("commodity"), Code: r.text("code"), Day: r.day("day"), Quantity: r.num("quantity", 0.001, 1e9), Claim: r.choice("claim"), TC: r.text("tc")}
			err = r.checked(func() error {
				l, err := h.svc.Buy(c.Actor(), l)
				next, message = path("/lots/%d", l.ID), lotMessage(l)
				return err
			})
			return next, err
		})
}

var (
	sellFields = []field{
		{Name: "customer", Label: "Customer", Kind: "text", Req: true},
		{Name: "document", Label: "Delivery note", Kind: "text", Req: true, Max: 80},
		{Name: "day", Label: "Day", Kind: "date", Req: true},
		{Name: "quantity", Label: "Quantity, kg", Kind: "number", Req: true},
		{Name: "claim", Label: "Sold as", Kind: "select", Req: true, Options: opts(domain.Claims)},
	}
	lossFields = []field{
		{Name: "day", Label: "Day", Kind: "date", Req: true},
		{Name: "quantity", Label: "Quantity, kg", Kind: "number", Req: true},
		{Name: "reason", Label: "Reason", Kind: "text", Req: true},
	}
	tcFields     = []field{{Name: "tc", Label: "Number", Kind: "text", Req: true, Max: 80}}
	reasonFields = []field{{Name: "reason", Label: "Reason", Kind: "text", Req: true}}
	toldFields   = []field{{Name: "how", Label: "How the customer was told", Kind: "text", Req: true}}
)

func (h *handler) lotShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.Lot(id)
	if err != nil {
		return err
	}
	l, left := v.Row.Lot, v.Row.Left
	p := record{Title: "Lot " + l.Code, Sub: v.Row.Commodity.Label(), Status: lotStatus(l), History: h.svc.History("lot", id)}
	if l.Problem != "" {
		kind := "warn"
		if l.Blocked {
			kind = "bad"
		}
		p.Notices = append(p.Notices, notice{kind, l.Problem})
	}
	p.Facts = []fact{{"Origin", txt(domain.Word(domain.LotKinds, l.Kind))}, {"Day", day(l.Day)}, {"Claim", claimCell(l.Claim)}, {"Quantity", txt(web.FormatFloat(l.Quantity) + " kg")}, {"Left", txt(web.FormatFloat(left) + " kg")}}
	if v.Row.Operator.ID != 0 {
		p.Facts = append(p.Facts, fact{"From", to(v.Row.Operator.Label(), path("/operators/%d", v.Row.Operator.ID))})
	}
	if v.Certificate.ID != 0 {
		p.Facts = append(p.Facts, fact{"Proven by certificate", to(v.Certificate.Number, path("/certificates/%d", v.Certificate.ID))})
	}
	if l.Kind == domain.LotBought {
		p.Facts = append(p.Facts, fact{"Transaction certificate", txt(l.TC)})
	}
	if l.Kind == domain.LotMade {
		p.Facts = append(p.Facts, fact{"Organic share", txt(fmt.Sprintf("%.1f %%", l.Share))}, fact{"Other agricultural ingredients", txt(web.FormatFloat(l.Other) + " kg")})
	}
	if l.DecidedBy != "" {
		p.Facts = append(p.Facts, fact{"Decision", txt(l.Decision).sub(l.DecidedBy)})
	}
	moves := newTable("What left this lot", "Nothing left the lot yet.", "Day", "What", "#Quantity, kg", "Where", "As")
	for _, m := range v.Moves {
		switch m.Kind {
		case domain.MoveSale:
			moves.add(day(m.Day), txt("Sold"), number(m.Quantity), txt(m.Customer).sub(m.Document), claimCell(m.Claim))
		case domain.MoveUse:
			moves.add(day(m.Day), txt("Processed"), number(m.Quantity), to(v.Names[m.IntoLot], path("/lots/%d", m.IntoLot)), cell{})
		default:
			moves.add(day(m.Day), txt("Loss"), number(m.Quantity), txt(m.Reason), cell{})
		}
	}
	p.Tables = []table{moves}
	today := map[string]string{"day": string(domain.Today()), "claim": l.Claim}
	if l.Blocked {
		today["claim"] = domain.Conventional
	}
	if c.User.Can("operator") {
		if left > 0 {
			sell := newPanel("Sell", path("/lots/%d/sell", id), "Save the sale", sellFields...)
			loss := newPanel("Loss", path("/lots/%d/loss", id), "Save the loss", lossFields...)
			sell.F, loss.F = web.NewForm(today), web.NewForm(today)
			p.Panels = append(p.Panels, sell, loss)
		}
		if l.Kind == domain.LotBought && l.TC == "" && l.Claim != domain.Conventional {
			q := newPanel("Transaction certificate", path("/lots/%d/tc", id), "Save", tcFields...)
			q.Hint = "When it arrives after the goods. A blocked lot still has to be released."
			p.Panels = append(p.Panels, q)
		}
	}
	if c.User.Can("supervisor") {
		if l.Blocked {
			q := newPanel("Release", path("/lots/%d/release", id), "Release", reasonFields...)
			q.Hint = "Possible when valid papers for the day of receipt are on file and nothing in the lot is blocked."
			p.Panels = append(p.Panels, q)
		}
		if l.Claim != domain.Conventional {
			q := newPanel("Take the claim away", path("/lots/%d/downgrade", id), "Downgrade", reasonFields...)
			q.Danger, q.Confirm = true, "Take the organic claim away from this lot and from everything made from it?"
			p.Panels = append(p.Panels, q)
		}
	}
	return c.Render("lot", p.Title, struct {
		record
		V domain.LotView
	}{p, v})
}

func sending(r reader, id int64) domain.Move {
	return domain.Move{LotID: id, Day: r.day("day"), Quantity: r.num("quantity", 0.001, 1e9)}
}

func (h *handler) lotSell(c *web.Ctx) error {
	return act(c, sellFields, "/lots/%d", "Sale saved.", func(id int64, r reader) error {
		m := sending(r, id)
		m.Customer, m.Document, m.Claim = r.text("customer"), r.text("document"), r.choice("claim")
		return r.checked(func() error { return h.svc.Sell(c.Actor(), m) })
	})
}

func (h *handler) lotLoss(c *web.Ctx) error {
	return act(c, lossFields, "/lots/%d", "Loss saved.", func(id int64, r reader) error {
		m := sending(r, id)
		m.Reason = r.text("reason")
		return r.checked(func() error { return h.svc.Lose(c.Actor(), m) })
	})
}

func (h *handler) lotTC(c *web.Ctx) error {
	return act(c, tcFields, "/lots/%d", "Certificate number saved.", func(id int64, r reader) error {
		s := r.text("tc")
		return r.checked(func() error { return h.svc.AddTC(c.Actor(), id, s) })
	})
}

func (h *handler) lotRelease(c *web.Ctx) error {
	return act(c, reasonFields, "/lots/%d", "Lot released.", func(id int64, r reader) error {
		s := r.text("reason")
		return r.checked(func() error { return h.svc.Decide(c.Actor(), id, true, s) })
	})
}

func (h *handler) lotDowngrade(c *web.Ctx) error {
	return act(c, reasonFields, "/lots/%d", "The claim was taken away.", func(id int64, r reader) error {
		s := r.text("reason")
		return r.checked(func() error { return h.svc.Decide(c.Actor(), id, false, s) })
	})
}

func (h *handler) saleTold(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	r := newReader(c.Form(), toldFields)
	how := r.text("how")
	if !r.f.OK() {
		return formFault(r.f)
	}
	lot, err := h.svc.Told(c.Actor(), id, how)
	if err != nil {
		return err
	}
	return c.Redirect(path("/lots/%d", lot), "ok", "Saved how the customer was told.")
}

// process shows the free lots and makes a new lot from the quantities that
// were entered.
func (h *handler) process(c *web.Ctx) error {
	products, err := h.commodities(anyCommodity)
	if err != nil {
		return err
	}
	list, err := h.svc.Lots()
	if err != nil {
		return err
	}
	var free []domain.LotRow
	for _, r := range list {
		if r.Left > 0 && !r.Lot.Blocked {
			free = append(free, r)
		}
	}
	sort.SliceStable(free, func(i, j int) bool { return free[i].Commodity.Code < free[j].Commodity.Code })
	fields := []field{
		{Name: "commodity", Label: "Product made", Kind: "select", Req: true, Options: products},
		{Name: "code", Label: "New lot number", Kind: "text", Req: true, Max: 60},
		{Name: "day", Label: "Day", Kind: "date", Req: true},
		{Name: "quantity", Label: "Output, kg", Kind: "number", Req: true, Hint: "Without added water and salt."},
		{Name: "other", Label: "Other agricultural ingredients, kg", Kind: "number", Hint: "Not organic ones that are not kept as lots here."},
	}
	settings, err := h.svc.Settings()
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"day": string(domain.Today())})
	show := func(invalid bool) error {
		d := struct {
			F      *web.Form
			Fields []field
			Free   []domain.LotRow
			Share  float64
		}{f, fields, free, settings.OrganicShare}
		if invalid {
			return c.RenderInvalid("process", "Record processing", d)
		}
		return c.Render("process", "Record processing", d)
	}
	if c.R.Method == http.MethodGet {
		return show(false)
	}
	f = c.Form()
	r := newReader(f, fields)
	l := domain.Lot{CommodityID: r.id("commodity"), Code: r.text("code"), Day: r.day("day"), Quantity: r.num("quantity", 0.001, 1e9), Other: r.num("other", 0, 1e9)}
	var parts []domain.Part
	for _, x := range free {
		if q := f.Float("lot"+web.IDString(x.Lot.ID), "Lot "+x.Lot.Code, 0, 1e9, false); q > 0 {
			parts = append(parts, domain.Part{LotID: x.Lot.ID, Quantity: q})
		}
	}
	if !f.OK() {
		return show(true)
	}
	if l, err = h.svc.Make(c.Actor(), l, parts); err != nil {
		if f.Absorb(err) {
			return show(true)
		}
		return err
	}
	return c.Redirect(path("/lots/%d", l.ID), "ok", fmt.Sprintf("%s Organic share %.1f %%.", lotMessage(l), l.Share))
}

func (h *handler) saleList(c *web.Ctx) (listing, error) {
	f, from, until, err := period(c, 90)
	if err != nil {
		return listing{}, err
	}
	f.Values.Set("q", c.Query("q"))
	l := listing{Title: "Sales", F: f, Fields: append([]field{{Name: "q", Label: "Search", Kind: "search"}}, periodFields...),
		Table: newTable("", "No sales in this period.", "Day", "Customer", "Delivery note", "Lot", "Product", "#Quantity, kg", "Sold as", "Customer to inform")}
	list, err := h.svc.Sales(from, until)
	for _, r := range list {
		m := r.Move
		if !domain.Has(m.Customer+" "+m.Document+" "+r.Row.Lot.Code+" "+r.Row.Commodity.Label(), c.Query("q")) {
			continue
		}
		state := cell{}
		if r.Bad {
			state = mark("bad", "Yes")
		} else if m.Recall != "" {
			state = mark("good", "Told").sub(m.Recall)
		}
		l.Table.add(day(m.Day), txt(m.Customer), txt(m.Document), to(r.Row.Lot.Code, path("/lots/%d", r.Row.Lot.ID)), txt(r.Row.Commodity.Label()), number(m.Quantity), claimCell(m.Claim), state)
	}
	return l, err
}

func (h *handler) balance(c *web.Ctx) (listing, error) {
	f, from, until, err := period(c, 365)
	if err != nil {
		return listing{}, err
	}
	l := listing{Title: "Mass balance", F: f, Fields: periodFields,
		Intro: "In kg. Closing = opening + bought + harvested + made − used − sold − lost. Lots stand under their present claim, blocked lots included.",
		Table: newTable("", "Nothing moved until the end of this period.", "Product", "Claim", "#Opening", "#Bought", "#Harvested", "#Made", "#Used", "#Sold with this claim", "#Sold with another claim", "#Lost", "#Closing", "#Yield of processing")}
	list, err := h.svc.Balance(from, until)
	for _, r := range list {
		yield := cell{Num: true}
		if r.Yield > 0 {
			yield.Text = fmt.Sprintf("%.1f%%", r.Yield)
		}
		n := func(v float64) cell { return number(math.Round(v*10) / 10) }
		l.Table.add(txt(r.Commodity.Label()), claimCell(r.Claim), n(r.Opening), n(r.Bought), n(r.Harvested), n(r.Made), n(r.Used), n(r.Sold), n(r.SoldLower), n(r.Lost), n(r.Closing), yield)
	}
	return l, err
}

func (h *handler) registerAPI(app *web.App) {
	app.API("GET /api/v1/proof", auth.Viewer, h.apiProof)
	app.API("GET /api/v1/fields", auth.Viewer, h.apiFields)
	app.API("GET /api/v1/lots", auth.Viewer, h.apiLots)
	app.API("POST /api/v1/lots", auth.Operator, h.apiBuy)
	app.API("POST /api/v1/inputs-used", auth.Operator, h.apiUse)
}

// apiProof tells a purchasing system whether a supplier may deliver a product
// with a claim today.
func (h *handler) apiProof(c *web.Ctx) error {
	o, x, cert, claim, problem, err := h.svc.Proof(c.Query("supplier"), c.Query("product"))
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"supplier": o.Code, "product": x.Code, "covered": problem == "", "claim": claim, "certificate": cert.Number, "covered_until": cert.Expires, "reason": problem, "transaction_certificate_needed": o.NeedTC})
}

func (h *handler) apiFields(c *web.Ctx) error {
	list, err := h.svc.Fields(0)
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0)
	for _, r := range list {
		if q := c.Query("farm"); q != "" && q != r.Operator.Code {
			continue
		}
		out = append(out, map[string]any{"farm": r.Operator.Code, "field": r.Field.Code, "name": r.Field.Name, "area_ha": r.Field.Area, "standard": r.Standard.Code, "counts_from": r.Clock, "annual_organic_from": r.AnnualFrom, "perennial_organic_from": r.PerennialEnd, "state": r.State()})
	}
	return c.JSON(http.StatusOK, map[string]any{"fields": out})
}

func lotJSON(l domain.Lot) map[string]any {
	return map[string]any{"id": l.ID, "lot": l.Code, "kind": l.Kind, "day": l.Day, "quantity_kg": l.Quantity, "claim": l.Claim, "blocked": l.Blocked, "problem": l.Problem}
}

func (h *handler) apiLots(c *web.Ctx) error {
	list, err := h.svc.Lots()
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0)
	for _, r := range list {
		if q := c.Query("lot"); q != "" && r.Lot.Code != q || len(out) == 500 {
			continue
		}
		x := lotJSON(r.Lot)
		x["product"], x["from"], x["left_kg"] = r.Commodity.Code, r.Operator.Code, r.Left
		out = append(out, x)
	}
	return c.JSON(http.StatusOK, map[string]any{"lots": out})
}

// apiDay reads a day, today when it is missing.
func apiDay(d domain.Day) (domain.Day, error) {
	if d == "" {
		return domain.Today(), nil
	}
	if x, err := readDay(string(d)); err != nil || x != d {
		return "", fault.Invalid("day", "day must be a date such as 2026-03-31.")
	}
	return d, nil
}

func (h *handler) apiBuy(c *web.Ctx) error {
	var in struct {
		Supplier string     `json:"supplier"`
		Product  string     `json:"product"`
		Lot      string     `json:"lot"`
		Day      domain.Day `json:"day"`
		Quantity float64    `json:"quantity_kg"`
		Claim    string     `json:"claim"`
		TC       string     `json:"transaction_certificate"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	d, err := apiDay(in.Day)
	if err != nil {
		return err
	}
	if in.Lot == "" || len(in.Lot) > 60 || len(in.TC) > 80 || !(in.Quantity > 0 && in.Quantity <= 1e9) {
		return fault.Invalid("", "lot (up to 60 characters) and quantity_kg above 0 are required.")
	}
	if domain.Word(domain.Claims, in.Claim) == in.Claim {
		return fault.Invalid("claim", "claim must be organic, conversion or conventional.")
	}
	o, x, _, _, _, err := h.svc.Proof(in.Supplier, in.Product)
	if err != nil {
		return err
	}
	l, err := h.svc.Buy(c.Actor(), domain.Lot{OperatorID: o.ID, CommodityID: x.ID, Code: in.Lot, Day: d, Quantity: in.Quantity, Claim: in.Claim, TC: in.TC})
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, lotJSON(l))
}

func (h *handler) apiUse(c *web.Ctx) error {
	var in struct {
		Farm       string     `json:"farm"`
		Field      string     `json:"field"`
		Input      string     `json:"input"`
		Day        domain.Day `json:"day"`
		Quantity   float64    `json:"quantity"`
		Reason     string     `json:"reason"`
		Permission string     `json:"permission"`
	}
	if err := c.ReadJSON(&in); err != nil {
		return err
	}
	d, err := apiDay(in.Day)
	if err != nil {
		return err
	}
	if in.Reason == "" || len(in.Reason) > 400 || len(in.Permission) > 400 || !(in.Quantity > 0 && in.Quantity <= 1e8) {
		return fault.Invalid("", "reason (up to 400 characters) and a quantity above 0 are required.")
	}
	f, i, err := h.svc.FindField(in.Farm, in.Field, in.Input)
	if err != nil {
		return err
	}
	n, problem, err := h.svc.Apply(c.Actor(), domain.Application{FieldID: f, InputID: i, Day: d, Quantity: in.Quantity, Reason: in.Reason, Permission: in.Permission})
	if err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, map[string]any{"farm": in.Farm, "field": in.Field, "input": in.Input, "day": d, "problem": problem, "lots_blocked": n})
}
