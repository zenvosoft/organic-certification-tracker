package domain

import (
	"fmt"
	"math"
	"sort"

	"zenvosoft.com/organic-certification-tracker/internal/platform/fault"
	"zenvosoft.com/organic-certification-tracker/internal/platform/store"
)

// clock returns the day from which the conversion counts, as seen on a day:
// the begin of the conversion, or the last prohibited use after it.
func (s *Service) clock(tx *store.Tx, f Field, on Day) Day {
	start := f.Start
	if start == "" {
		return ""
	}
	for _, a := range s.applications.List(tx, func(a Application) bool {
		return a.FieldID == f.ID && a.Status == InputProhibited && a.Day <= on
	}) {
		start = max(start, a.Day)
	}
	for _, p := range s.plantings.List(tx, func(p Planting) bool { return p.FieldID == f.ID && p.Seed == "treated" && p.Sown <= on }) {
		start = max(start, p.Sown)
	}
	return start
}

// PlantingRow is a crop with its names and harvest.
type PlantingRow struct {
	Planting  Planting
	Commodity Commodity
	Field     Field
	Operator  Operator
	State     string // of a harvest today, or on the last day of the crop
	Harvested float64
	Lots      []Lot
}

// PerHa is the harvest so far in kg per hectare.
func (r PlantingRow) PerHa() float64 {
	if r.Planting.Area <= 0 {
		return 0
	}
	return r.Harvested / r.Planting.Area
}

// FieldRow is a field with its state today.
type FieldRow struct {
	Field        Field
	Operator     Operator
	Standard     Standard
	Clock        Day // the conversion counts from here
	AnnualFrom   Day // annual crops are organic when sown or harvested from here
	PerennialEnd Day // perennial crops are organic when harvested from here
	Growing      []PlantingRow
	Restarted    bool
}

func (s *Service) fieldRow(tx *store.Tx, f Field) FieldRow {
	r := FieldRow{Field: f, Clock: s.clock(tx, f, Today())}
	r.Operator, _ = s.operators.Get(tx, f.OperatorID)
	r.Standard, _ = s.standards.Get(tx, f.StandardID)
	r.AnnualFrom, r.PerennialEnd = r.Clock.AddMonths(int(r.Standard.AnnualMonths)), r.Clock.AddMonths(int(r.Standard.PerennialMonths))
	r.Restarted = r.Clock != f.Start
	for _, p := range s.plantings.List(tx, func(p Planting) bool { return p.FieldID == f.ID && p.Ended == "" }) {
		r.Growing = append(r.Growing, s.plantingRow(tx, p))
	}
	return r
}

// State is the state of the land today for a new annual crop.
func (r FieldRow) State() string { return FieldState(r.Standard, r.Clock, false, Today(), Today()) }

func (s *Service) plantingRow(tx *store.Tx, p Planting) PlantingRow {
	r := PlantingRow{Planting: p}
	r.Commodity, _ = s.commodities.Get(tx, p.CommodityID)
	r.Field, _ = s.fields.Get(tx, p.FieldID)
	r.Operator, _ = s.operators.Get(tx, r.Field.OperatorID)
	st, _ := s.standards.Get(tx, r.Field.StandardID)
	on := Today()
	if p.Ended != "" {
		on = p.Ended
	}
	r.State = FieldState(st, s.clock(tx, r.Field, on), r.Commodity.Perennial, p.Sown, on)
	r.Lots = s.lots.List(tx, func(l Lot) bool { return l.PlantingID == p.ID })
	for _, l := range r.Lots {
		r.Harvested += l.Quantity
	}
	return r
}

// Fields lists the fields, all of them or those of one farm.
func (s *Service) Fields(operator int64) ([]FieldRow, error) {
	return read(s, func(tx *store.Tx) ([]FieldRow, error) {
		var out []FieldRow
		for _, f := range s.fields.List(tx, func(f Field) bool { return operator == 0 || f.OperatorID == operator }) {
			out = append(out, s.fieldRow(tx, f))
		}
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].Operator.Code+"\x00"+out[i].Field.Code < out[j].Operator.Code+"\x00"+out[j].Field.Code
		})
		return out, nil
	})
}

// ApplicationRow is a use of an input with its name.
type ApplicationRow struct {
	Application Application
	Input       Input
}

// FieldView is a field with its whole record.
type FieldView struct {
	FieldRow
	Uses      []ApplicationRow
	Plantings []PlantingRow
	ManureN   float64 // kg N per hectare from manure in this year
	Limit     float64
}

// Field returns one field with its record.
func (s *Service) Field(id int64) (FieldView, error) {
	return read(s, func(tx *store.Tx) (FieldView, error) {
		f, err := s.fields.Get(tx, id)
		if err != nil {
			return FieldView{}, err
		}
		v := FieldView{FieldRow: s.fieldRow(tx, f), ManureN: s.manureN(tx, id, Today()), Limit: s.rules(tx).ManureN}
		for _, a := range s.applications.List(tx, func(a Application) bool { return a.FieldID == id }) {
			i, _ := s.inputs.Get(tx, a.InputID)
			v.Uses = append(v.Uses, ApplicationRow{a, i})
		}
		sort.SliceStable(v.Uses, func(i, j int) bool { return v.Uses[i].Application.Day > v.Uses[j].Application.Day })
		for _, p := range s.plantings.List(tx, func(p Planting) bool { return p.FieldID == id }) {
			v.Plantings = append(v.Plantings, s.plantingRow(tx, p))
		}
		sort.SliceStable(v.Plantings, func(i, j int) bool { return v.Plantings[i].Planting.Sown > v.Plantings[j].Planting.Sown })
		return v, nil
	})
}

func (s *Service) checkField(tx *store.Tx, f Field) error {
	o, err := s.operators.Get(tx, f.OperatorID)
	if err != nil || o.Kind == "supplier" {
		return fault.Invalid("operator", "Choose a farm.")
	}
	if _, err := s.standards.Get(tx, f.StandardID); err != nil {
		return fault.Invalid("standard", "Choose a standard.")
	}
	if f.Start > Today() {
		return fault.Invalid("start", "The conversion cannot begin in the future.")
	}
	if f.Start != "" && f.Proof == "" {
		return fault.Invalid("proof", "Name the evidence for the begin of the conversion, for example the contract with the control body.")
	}
	if _, dup := s.fields.First(tx, func(o Field) bool { return o.OperatorID == f.OperatorID && same(o.Code, f.Code) && o.ID != f.ID }); dup {
		return fault.Invalid("code", "Field %s already exists on this farm.", f.Code)
	}
	return nil
}

// SaveField adds or changes a field.
func (s *Service) SaveField(actor string, f Field) (int64, error) {
	return s.change(actor, "saved", "field", func(tx *store.Tx) (int64, string, error) {
		if err := s.checkField(tx, f); err != nil {
			return 0, "", err
		}
		if f.ID != 0 {
			used := 0.0
			for _, p := range s.plantings.List(tx, func(p Planting) bool { return p.FieldID == f.ID && p.Ended == "" }) {
				used += p.Area
			}
			if used > f.Area+1e-6 {
				return 0, "", fault.Invalid("area", "Crops on %g ha are growing on this field.", used)
			}
			if old, _ := s.fields.Get(tx, f.ID); old.Start != f.Start || old.StandardID != f.StandardID {
				if _, any := s.plantings.First(tx, func(p Planting) bool {
					return p.FieldID == f.ID && s.lots.Count(tx, func(l Lot) bool { return l.PlantingID == p.ID }) > 0
				}); any {
					return 0, "", fault.Invalid("start", "Lots were harvested on the strength of this date and standard. They cannot be changed any more.")
				}
			}
		}
		err := put(tx, s.fields, &f)
		return f.ID, fmt.Sprintf("%s %s, %g ha, conversion from %s (%s), active %t", f.Code, f.Name, f.Area, f.Start, f.Proof, f.Active), err
	})
}

// FieldImport is one line of a field list.
type FieldImport struct {
	Farm, Standard string
	Field          Field
}

// ImportFields adds fields. Known ones are skipped. It stores all or none.
func (s *Service) ImportFields(actor string, rows []FieldImport) (added, known int, err error) {
	_, err = s.change(actor, "imported", "field", func(tx *store.Tx) (int64, string, error) {
		for n, r := range rows {
			o, ok := s.operators.First(tx, func(o Operator) bool { return same(o.Code, r.Farm) })
			if !ok {
				return 0, "", fault.Invalid("text", "Row %d: there is no farm %q.", n+1, r.Farm)
			}
			st, ok := s.standards.First(tx, func(x Standard) bool { return same(x.Code, r.Standard) })
			if !ok {
				return 0, "", fault.Invalid("text", "Row %d: there is no standard %q.", n+1, r.Standard)
			}
			f := r.Field
			f.OperatorID, f.StandardID, f.Active = o.ID, st.ID, true
			if _, dup := s.fields.First(tx, func(x Field) bool { return x.OperatorID == o.ID && same(x.Code, f.Code) }); dup {
				known++
				continue
			}
			if err := s.checkField(tx, f); err != nil {
				return 0, "", fault.Invalid("text", "Row %d: %s", n+1, err.Error())
			}
			if err := s.fields.Insert(tx, &f); err != nil {
				return 0, "", err
			}
			added++
		}
		return 0, fmt.Sprintf("Added %d, already known %d", added, known), nil
	})
	return added, known, err
}

// manureN adds up the nitrogen from manure in the calendar year of a day.
func (s *Service) manureN(tx *store.Tx, field int64, on Day) (sum float64) {
	for _, a := range s.applications.List(tx, func(a Application) bool { return a.FieldID == field && a.Day[:4] == on[:4] }) {
		if i, _ := s.inputs.Get(tx, a.InputID); i.Kind == "manure" {
			sum += a.NPerHa
		}
	}
	return sum
}

// Apply records the use of an input. The record is always taken, because it
// is a fact. A prohibited input restarts the conversion and blocks what was
// harvested since.
//
// N per hectare = quantity x N content in percent / 100 / area of the field.
func (s *Service) Apply(actor string, a Application) (blocked int, problem string, err error) {
	_, err = s.change(actor, "input used", "field", func(tx *store.Tx) (int64, string, error) {
		f, err := s.fields.Get(tx, a.FieldID)
		if err != nil {
			return 0, "", err
		}
		i, err := s.inputs.Get(tx, a.InputID)
		if err != nil || !i.Active {
			return 0, "", fault.Invalid("input", "Choose an input.")
		}
		if a.Day > Today() {
			return 0, "", fault.Invalid("day", "The day is in the future.")
		}
		if i.Status == InputRestricted && a.Permission == "" {
			return 0, "", fault.Invalid("permission", "%s may be used only with permission. Enter who gave it and its reference.", i.Label())
		}
		a.Status, a.By, a.NPerHa = i.Status, actor, a.Quantity*i.Nitrogen/100/f.Area
		if i.Kind == "manure" {
			if sum, limit := s.manureN(tx, f.ID, a.Day)+a.NPerHa, s.rules(tx).ManureN; sum > limit+1e-9 {
				a.Problem = fmt.Sprintf("Nitrogen from manure in this year is %.1f kg/ha, the limit is %g.", sum, limit)
			}
		}
		if i.Status == InputProhibited {
			a.Problem = "Prohibited substance. The conversion of the field starts again on " + a.Day.String() + "."
		}
		if err := s.applications.Insert(tx, &a); err != nil {
			return 0, "", err
		}
		problem = a.Problem
		if i.Status == InputProhibited {
			if blocked, err = s.blockField(tx, f, a.Day, i.Name+" was used on field "+f.Code+" on "+a.Day.String()+"."); err != nil {
				return 0, "", err
			}
		}
		return f.ID, fmt.Sprintf("%s on %s, %g kg or l, %.1f kg N/ha. %s", i.Label(), a.Day, a.Quantity, a.NPerHa, a.Problem), nil
	})
	return blocked, problem, err
}

// blockField stops the lots harvested from a field since a day.
func (s *Service) blockField(tx *store.Tx, f Field, since Day, problem string) (blocked int, err error) {
	for _, p := range s.plantings.List(tx, func(p Planting) bool { return p.FieldID == f.ID }) {
		for _, l := range s.lots.List(tx, func(l Lot) bool { return l.PlantingID == p.ID && l.Day >= since }) {
			n, err := s.block(tx, l, problem)
			if err != nil {
				return blocked, err
			}
			blocked += n
		}
	}
	return blocked, nil
}

// Plant records a new crop. Treated seed restarts the conversion like a
// prohibited input.
func (s *Service) Plant(actor string, p Planting) (int64, error) {
	return s.change(actor, "sown", "field", func(tx *store.Tx) (int64, string, error) {
		f, err := s.fields.Get(tx, p.FieldID)
		if err != nil {
			return 0, "", err
		}
		c, err := s.commodities.Get(tx, p.CommodityID)
		if err != nil || !c.Crop || !c.Active {
			return 0, "", fault.Invalid("commodity", "Choose a crop.")
		}
		if p.Sown > Today() {
			return 0, "", fault.Invalid("sown", "The day is in the future.")
		}
		if p.Seed == "untreated" && p.SeedRef == "" {
			return 0, "", fault.Invalid("seed_ref", "Seed that is not organic needs a permission. Enter its reference.")
		}
		used := p.Area
		for _, x := range s.plantings.List(tx, func(x Planting) bool { return x.FieldID == f.ID && (x.Ended == "" || x.Ended > p.Sown) }) {
			used += x.Area
		}
		if used > f.Area+1e-6 {
			return 0, "", fault.Invalid("area", "The field has %g ha. With the other crops on that day it would be %g ha.", f.Area, math.Round(used*1000)/1000)
		}
		p.By = actor
		if err := s.plantings.Insert(tx, &p); err != nil {
			return 0, "", err
		}
		if p.Seed == "treated" {
			_, err = s.blockField(tx, f, p.Sown, "Seed or plants that are not allowed were used on field "+f.Code+" on "+p.Sown.String()+".")
		}
		return f.ID, fmt.Sprintf("%s on %g ha, %s, seed: %s %s", c.Label(), p.Area, p.Sown, Word(SeedKinds, p.Seed), p.SeedRef), err
	})
}

// EndPlanting closes a crop after the last harvest.
func (s *Service) EndPlanting(actor string, id int64, day Day) (field int64, err error) {
	return s.change(actor, "crop ended", "field", func(tx *store.Tx) (int64, string, error) {
		p, err := s.plantings.Get(tx, id)
		if err != nil {
			return 0, "", err
		}
		if p.Ended != "" {
			return 0, "", fault.Invalid("", "The crop has already ended.")
		}
		last := p.Sown
		for _, l := range s.lots.List(tx, func(l Lot) bool { return l.PlantingID == id }) {
			last = max(last, l.Day)
		}
		if day < last || day > Today() {
			return 0, "", fault.Invalid("ended", "The day must lie between the last harvest or sowing (%s) and today.", last)
		}
		p.Ended = day
		c, _ := s.commodities.Get(tx, p.CommodityID)
		err = s.plantings.Update(tx, &p)
		return p.FieldID, c.Label() + " until " + day.String(), err
	})
}

// Planting returns one crop.
func (s *Service) Planting(id int64) (PlantingRow, error) {
	return read(s, func(tx *store.Tx) (PlantingRow, error) {
		p, err := s.plantings.Get(tx, id)
		if err != nil {
			return PlantingRow{}, err
		}
		return s.plantingRow(tx, p), nil
	})
}

// Harvest makes a lot from a crop. Its state follows from the field record. A
// farm needs a valid certificate that names the crop to claim more than
// "not organic". A yield that is not plausible blocks the lot.
func (s *Service) Harvest(actor string, planting int64, l Lot) (Lot, error) {
	_, err := s.change(actor, "harvested", "lot", func(tx *store.Tx) (int64, string, error) {
		p, err := s.plantings.Get(tx, planting)
		if err != nil {
			return 0, "", err
		}
		r := s.plantingRow(tx, p)
		if l.Day < p.Sown || l.Day > Today() || p.Ended != "" && l.Day > p.Ended {
			return 0, "", fault.Invalid("day", "The day must lie between sowing (%s) and the end of the crop or today.", p.Sown)
		}
		if err := s.freeCode(tx, l.Code); err != nil {
			return 0, "", err
		}
		st, _ := s.standards.Get(tx, r.Field.StandardID)
		l.Kind, l.By, l.PlantingID, l.CommodityID, l.OperatorID = LotHarvest, actor, planting, p.CommodityID, r.Field.OperatorID
		l.Claim = FieldState(st, s.clock(tx, r.Field, l.Day), r.Commodity.Perennial, p.Sown, l.Day)
		if l.Claim != Conventional {
			cert, claim, problem := s.certFor(tx, l.OperatorID, l.CommodityID, l.Day)
			l.CertificateID = cert.ID
			switch {
			case problem != "":
				l.Blocked, l.Problem = true, "The farm has no valid papers: "+problem+"."
			case rank(claim) < rank(l.Claim):
				l.Claim, l.Problem = claim, "Certificate "+cert.Number+" names the crop only as: "+Word(Claims, claim)+"."
			}
			if limit := r.Commodity.MaxYield * p.Area; r.Commodity.MaxYield > 0 && r.Harvested+l.Quantity > limit {
				l.Blocked = true
				l.Problem = fmt.Sprintf("The harvest of this crop would be %.0f kg/ha. More than %g kg/ha is not plausible.", (r.Harvested+l.Quantity)/p.Area, r.Commodity.MaxYield)
			}
		}
		err = s.lots.Insert(tx, &l)
		return l.ID, fmt.Sprintf("%s: %g kg of %s from field %s, %s. %s", l.Code, l.Quantity, r.Commodity.Label(), r.Field.Code, Word(Claims, l.Claim), l.Problem), err
	})
	return l, err
}

func (s *Service) freeCode(tx *store.Tx, code string) error {
	if _, dup := s.lots.First(tx, func(o Lot) bool { return same(o.Code, code) }); dup {
		return fault.Invalid("code", "Lot %s already exists.", code)
	}
	return nil
}
