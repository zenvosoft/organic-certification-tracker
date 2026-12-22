package handlers

import (
	"fmt"
	"strconv"

	"zenvosoft.com/organic-certification-tracker/internal/domain"
	"zenvosoft.com/organic-certification-tracker/internal/platform/fault"
	"zenvosoft.com/organic-certification-tracker/internal/platform/web"
)

func fieldTable(title string, list []domain.FieldRow, farm bool) table {
	heads := []string{"Field", "#Area, ha", "Standard", "Conversion counts from", "Annual crops organic from", "Perennial crops organic from", "Growing", "Land today"}
	if farm {
		heads = append([]string{"Farm"}, heads...)
	}
	t := newTable(title, "No fields.", heads...)
	for _, r := range list {
		var crops []string
		for _, p := range r.Growing {
			crops = append(crops, p.Commodity.Name)
		}
		clock := day(r.Clock)
		if r.Restarted {
			clock = clock.sub("started again")
		}
		row := []cell{to(r.Field.Code, path("/fields/%d", r.Field.ID)).sub(r.Field.Name), number(r.Field.Area), txt(r.Standard.Code), clock, day(r.AnnualFrom), day(r.PerennialEnd), txt(join(crops)), claimCell(r.State())}
		if farm {
			row = append([]cell{txt(r.Operator.Label())}, row...)
		}
		t.add(row...)
	}
	return t
}

func (h *handler) fieldList(c *web.Ctx) (listing, error) {
	farms, err := h.operators(isFarm)
	if err != nil {
		return listing{}, err
	}
	l := listing{Title: "Fields", Fields: []field{{Name: "q", Label: "Search", Kind: "search"}, {Name: "farm", Label: "Farm", Kind: "select", Options: farms}, {Name: "state", Label: "Land today", Kind: "select", Options: opts(domain.Claims)}},
		Intro: "Land today: the state of an annual crop that would be sown and harvested today."}
	if c.User.Can("operator") {
		l.Links = []link{{"Add a field", "/fields/new", true}, {"Import", "/fields/import", false}}
	}
	list, err := h.svc.Fields(queryID(c, "farm"))
	var keep []domain.FieldRow
	for _, r := range list {
		if s := c.Query("state"); domain.Has(r.Field.Code+" "+r.Field.Name, c.Query("q")) && (s == "" || s == r.State()) {
			keep = append(keep, r)
		}
	}
	l.Table = fieldTable("", keep, true)
	return l, err
}

func (h *handler) fieldEdit(c *web.Ctx) error {
	id, err := optionalID(c)
	if err != nil {
		return err
	}
	farms, err := h.operators(isFarm)
	if err != nil {
		return err
	}
	standards, err := h.standards()
	if err != nil {
		return err
	}
	fields := []field{
		{Name: "operator", Label: "Farm", Kind: "select", Req: true, Options: farms},
		{Name: "code", Label: "Field code", Kind: "text", Req: true, Max: 40},
		{Name: "name", Label: "Name or place", Kind: "text"},
		{Name: "area", Label: "Area, hectares", Kind: "number", Req: true},
		{Name: "standard", Label: "Standard", Kind: "select", Req: true, Options: standards},
		{Name: "start", Label: "Conversion began", Kind: "date", Hint: "Empty for land that is not organic."},
		{Name: "proof", Label: "Evidence for this day", Kind: "text", Hint: "Contract with the control body, or its decision on earlier years."},
		{Name: "neighbours", Label: "Neighbours and risks", Kind: "area", Max: 1000, Hint: "Drift from sprayed fields, roads, flooding."},
		{Name: "buffer", Label: "Buffer strip, metres", Kind: "number"},
		{Name: "active", Label: "In use", Kind: "check"},
	}
	f, title, cancel := domain.Field{Active: true}, "Add a field", "/fields"
	v := map[string]string{"operator": c.Query("operator"), "active": "on"}
	if id != 0 {
		r, err := h.svc.Field(id)
		if err != nil {
			return err
		}
		f, title, cancel = r.Field, "Edit field "+r.Field.Code, path("/fields/%d", id)
		v = map[string]string{"operator": web.IDString(f.OperatorID), "code": f.Code, "name": f.Name, "area": web.FormatFloat(f.Area), "standard": web.IDString(f.StandardID), "start": string(f.Start),
			"proof": f.Proof, "neighbours": f.Neighbours, "buffer": web.FormatFloat(f.Buffer), "active": web.Checked(f.Active)}
	}
	return run(c, form{Title: title, Fields: fields, Cancel: cancel}, v, func(r reader) (next string, err error) {
		f.OperatorID, f.Code, f.Name, f.Area, f.StandardID, f.Start = r.id("operator"), r.text("code"), r.text("name"), r.num("area", 0.001, 100000), r.id("standard"), r.day("start")
		f.Proof, f.Neighbours, f.Buffer, f.Active = r.text("proof"), r.text("neighbours"), r.num("buffer", 0, 10000), r.yes("active")
		err = r.checked(func() error {
			id, err := h.svc.SaveField(c.Actor(), f)
			next = path("/fields/%d", id)
			return err
		})
		return next, err
	})
}

func (h *handler) fieldImport(c *web.Ctx) error {
	fields := []field{{Name: "file", Label: "CSV file", Kind: "file"}, {Name: "text", Label: "Or paste the lines", Kind: "area"}}
	message := ""
	p := form{Title: "Import fields", Button: "Import", Fields: fields, Cancel: "/fields", Done: &message,
		Intro: "First line: farm,field,name,area,standard,start,proof,buffer. Farm and standard are codes that exist here, area is in hectares, start is a day such as 2024-03-31. Known fields are skipped. If one row is wrong, nothing is imported."}
	return run(c, p, nil, func(r reader) (string, error) {
		rows, err := csvRows(upload(c, r.f), "farm", "field", "area", "standard")
		if err != nil {
			return "", err
		}
		var in []domain.FieldImport
		for i, row := range rows {
			area, err := strconv.ParseFloat(row["area"], 64)
			if err != nil || !(area >= 0.001 && area <= 100000) || row["field"] == "" || len([]rune(row["field"])) > 40 {
				return "", fault.Invalid("text", "Row %d: a field code (up to 40 characters) and an area above 0 with a decimal point are required.", i+1)
			}
			start, err := readDay(row["start"])
			if err != nil {
				return "", fault.Invalid("text", "Row %d: %q is not a day such as 2024-03-31.", i+1, row["start"])
			}
			buffer := 0.0
			if row["buffer"] != "" {
				if buffer, err = strconv.ParseFloat(row["buffer"], 64); err != nil || !(buffer >= 0 && buffer <= 10000) {
					return "", fault.Invalid("text", "Row %d: buffer must be metres.", i+1)
				}
			}
			in = append(in, domain.FieldImport{Farm: row["farm"], Standard: row["standard"], Field: domain.Field{Code: row["field"], Name: row["name"], Area: area, Start: start, Proof: row["proof"], Buffer: buffer}})
		}
		added, known, err := h.svc.ImportFields(c.Actor(), in)
		message = fmt.Sprintf("Fields added: %d. Already known: %d.", added, known)
		return "/fields", err
	})
}

// progress is one bar of the conversion.
type progress struct {
	Label     string
	Until     domain.Day
	Done, All int // days
	Reached   bool
}

func (h *handler) fieldShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.Field(id)
	if err != nil {
		return err
	}
	f, today := v.Field, domain.Today()
	p := record{Title: "Field " + f.Code + " " + f.Name, Sub: v.Operator.Label(), Status: claimCell(v.State()), History: h.svc.History("field", id),
		Links: []link{{"Farm", path("/operators/%d", v.Operator.ID), false}},
		Facts: []fact{{"Area", txt(web.FormatFloat(f.Area) + " ha")}, {"Standard", txt(v.Standard.Code + " " + v.Standard.Name)}, {"Conversion began", day(f.Start).sub(f.Proof)}, {"Conversion counts from", day(v.Clock)},
			{"Nitrogen from manure in " + string(today[:4]), txt(fmt.Sprintf("%.1f of %s kg/ha", v.ManureN, web.FormatFloat(v.Limit)))}, {"Buffer strip", txt(web.FormatFloat(f.Buffer) + " m")}, {"Neighbours and risks", txt(f.Neighbours)}}}
	if v.Restarted {
		p.Notices = append(p.Notices, notice{"bad", "The conversion started again on " + v.Clock.String() + " because of a prohibited input or seed."})
	}
	if v.ManureN > v.Limit {
		p.Notices = append(p.Notices, notice{"bad", "More nitrogen from manure than the rules allow for this year."})
	}
	var bars []progress
	if v.Clock != "" {
		add := func(label string, until domain.Day) {
			all := v.Clock.DaysUntil(until)
			bars = append(bars, progress{label, until, min(max(v.Clock.DaysUntil(today), 0), all), all, today >= until})
		}
		if v.Standard.InConversion > 0 {
			add("Harvest may be sold as in conversion", v.Clock.AddMonths(int(v.Standard.InConversion)))
		}
		if v.Standard.BeforeSowing {
			add("Annual crops sown from this day are organic", v.AnnualFrom)
		} else {
			add("Annual crops harvested from this day are organic", v.AnnualFrom)
		}
		add("Perennial crops harvested from this day are organic", v.PerennialEnd)
	}
	crops := newTable("Crops", "Nothing was sown yet.", "Crop", "", "", "#Area, ha", "Sown", "Ended", "Seed", "#Harvest, kg", "#kg/ha", "Harvest today is")
	for _, r := range v.Plantings {
		x := r.Planting
		state := claimCell(r.State)
		var next, end cell
		if x.Ended != "" {
			state = txt("–")
		} else if c.User.Can("operator") {
			next, end = to("Harvest", path("/crops/%d/harvest", x.ID)), to("End", path("/crops/%d/end", x.ID))
		}
		crops.add(txt(r.Commodity.Label()), next, end, number(x.Area), day(x.Sown), day(x.Ended), txt(domain.Word(domain.SeedKinds, x.Seed)).sub(x.SeedRef), number(r.Harvested), cell{Text: fmt.Sprintf("%.0f", r.PerHa()), Num: true}, state)
	}
	uses := newTable("Inputs", "No input was recorded.", "Day", "Input", "#kg or l", "#kg N/ha", "Status then", "Reason", "Problem")
	for _, r := range v.Uses {
		a := r.Application
		uses.add(day(a.Day), txt(r.Input.Label()), number(a.Quantity), cell{Text: fmt.Sprintf("%.1f", a.NPerHa), Num: true}, inputStatus(a.Status).sub(a.Permission), txt(a.Reason), txt(a.Problem))
	}
	p.Tables = []table{crops, uses}
	if c.User.Can("operator") {
		p.Links = append([]link{{"Record an input", path("/fields/%d/use", id), true}, {"Record sowing", path("/fields/%d/sow", id), true}}, p.Links...)
	}
	if c.User.Can("supervisor") {
		p.Links = append(p.Links, link{"Edit", path("/fields/%d/edit", id), false})
	}
	return c.Render("field", p.Title, struct {
		record
		Bars []progress
	}{p, bars})
}

func (h *handler) fieldUse(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.Field(id)
	if err != nil {
		return err
	}
	list, err := h.svc.Inputs()
	if err != nil {
		return err
	}
	var inputs []web.Option
	for _, i := range list {
		if i.Active {
			inputs = append(inputs, web.Option{Value: web.IDString(i.ID), Label: i.Label() + " (" + domain.Word(domain.InputStates, i.Status) + ")"})
		}
	}
	fields := []field{
		{Name: "input", Label: "Input", Kind: "select", Req: true, Options: inputs},
		{Name: "day", Label: "Day", Kind: "date", Req: true},
		{Name: "quantity", Label: "Quantity on the whole field, kg or litres", Kind: "number", Req: true},
		{Name: "reason", Label: "Reason", Kind: "text", Req: true, Hint: "Need of the soil, or the pest and what was tried before."},
		{Name: "permission", Label: "Permission", Kind: "text", Hint: "Who gave it, with reference. Required for restricted inputs."},
	}
	message := "Input recorded."
	return run(c, form{Title: "Input on field " + v.Field.Code, Fields: fields, Cancel: path("/fields/%d", id), Done: &message,
		Intro: fmt.Sprintf("The field has %s ha. Record what really happened, also when it was a mistake or drift from a neighbour. A prohibited input starts the conversion again.", web.FormatFloat(v.Field.Area))},
		map[string]string{"day": string(domain.Today())}, func(r reader) (string, error) {
			a := domain.Application{FieldID: id, InputID: r.id("input"), Day: r.day("day"), Quantity: r.num("quantity", 0.001, 1e8), Reason: r.text("reason"), Permission: r.text("permission")}
			return path("/fields/%d", id), r.checked(func() error {
				n, problem, err := h.svc.Apply(c.Actor(), a)
				if problem != "" {
					message = fmt.Sprintf("Input recorded. %s Lots blocked: %d.", problem, n)
				}
				return err
			})
		})
}

func (h *handler) fieldSow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.Field(id)
	if err != nil {
		return err
	}
	crops, err := h.commodities(isCrop)
	if err != nil {
		return err
	}
	fields := []field{
		{Name: "commodity", Label: "Crop", Kind: "select", Req: true, Options: crops},
		{Name: "area", Label: "Area, hectares", Kind: "number", Req: true},
		{Name: "sown", Label: "Sown or planted", Kind: "date", Req: true, Hint: "For old trees and vines, the day of planting."},
		{Name: "seed", Label: "Seed or plants", Kind: "select", Req: true, Options: opts(domain.SeedKinds)},
		{Name: "seed_ref", Label: "Seed lot, or permission", Kind: "text"},
	}
	return run(c, form{Title: "Sowing on field " + v.Field.Code, Fields: fields, Cancel: path("/fields/%d", id)},
		map[string]string{"area": web.FormatFloat(v.Field.Area), "sown": string(domain.Today()), "seed": "organic"}, func(r reader) (string, error) {
			p := domain.Planting{FieldID: id, CommodityID: r.id("commodity"), Area: r.num("area", 0.001, 100000), Sown: r.day("sown"), Seed: r.choice("seed"), SeedRef: r.text("seed_ref")}
			return path("/fields/%d", id), r.checked(func() error { _, err := h.svc.Plant(c.Actor(), p); return err })
		})
}

func (h *handler) harvest(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	p, err := h.svc.Planting(id)
	if err != nil {
		return err
	}
	fields := []field{
		{Name: "code", Label: "New lot number", Kind: "text", Req: true, Max: 60},
		{Name: "day", Label: "Day of harvest", Kind: "date", Req: true},
		{Name: "quantity", Label: "Quantity, kg", Kind: "number", Req: true},
	}
	intro := fmt.Sprintf("Field %s, %s ha, sown on %s. Harvested so far: %s kg.", p.Field.Code, web.FormatFloat(p.Planting.Area), p.Planting.Sown, web.FormatFloat(p.Harvested))
	if p.Commodity.MaxYield > 0 {
		intro += fmt.Sprintf(" Plausible in total: up to %s kg.", web.FormatFloat(p.Commodity.MaxYield*p.Planting.Area))
	}
	message := ""
	return run(c, form{Title: "Harvest of " + p.Commodity.Label(), Intro: intro, Button: "Save the lot", Fields: fields, Cancel: path("/fields/%d", p.Field.ID), Done: &message},
		map[string]string{"day": string(domain.Today())}, func(r reader) (next string, err error) {
			l := domain.Lot{Code: r.text("code"), Day: r.day("day"), Quantity: r.num("quantity", 0.001, 1e9)}
			err = r.checked(func() error {
				l, err := h.svc.Harvest(c.Actor(), id, l)
				next, message = path("/lots/%d", l.ID), lotMessage(l)
				return err
			})
			return next, err
		})
}

func (h *handler) cropEnd(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	p, err := h.svc.Planting(id)
	if err != nil {
		return err
	}
	fields := []field{{Name: "ended", Label: "Last day of the crop", Kind: "date", Req: true}}
	return run(c, form{Title: "End of " + p.Commodity.Label(), Intro: "After the last harvest, or when the crop was ploughed in. The area is free again from that day.", Fields: fields, Cancel: path("/fields/%d", p.Field.ID)},
		map[string]string{"ended": string(domain.Today())}, func(r reader) (string, error) {
			d := r.day("ended")
			return path("/fields/%d", p.Field.ID), r.checked(func() error { _, err := h.svc.EndPlanting(c.Actor(), id, d); return err })
		})
}

func (h *handler) yields(c *web.Ctx) (listing, error) {
	f, from, to_, err := period(c, 365)
	if err != nil {
		return listing{}, err
	}
	l := listing{Title: "Crops and yields", F: f, Fields: periodFields, Intro: "Crops that stood on a field in the period. Share = harvest per hectare ÷ highest plausible yield × 100.",
		Table: newTable("", "No crops in this period.", "Farm", "Field", "Crop", "Sown", "Ended", "#Area, ha", "#Harvest, kg", "#kg/ha", "#Share")}
	list, err := h.svc.Yields(from, to_)
	for _, r := range list {
		share := cell{Num: true}
		if r.Commodity.MaxYield > 0 {
			share.Text = fmt.Sprintf("%.1f%%", r.Share)
		}
		l.Table.add(txt(r.Operator.Label()), to(r.Field.Code, path("/fields/%d", r.Field.ID)), txt(r.Commodity.Label()), day(r.Planting.Sown), day(r.Planting.Ended), number(r.Planting.Area), number(r.Harvested), cell{Text: fmt.Sprintf("%.0f", r.PerHa()), Num: true}, share)
	}
	return l, err
}
