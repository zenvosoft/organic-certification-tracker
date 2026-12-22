package domain

import (
	"fmt"
	"sort"

	"zenvosoft.com/organic-certification-tracker/internal/platform/fault"
	"zenvosoft.com/organic-certification-tracker/internal/platform/store"
)

// OperatorRow is a farm or supplier with its state today.
type OperatorRow struct {
	Operator Operator
	Until    Day // the latest end of a valid certificate
	Problem  string
	Fields   int
	Area     float64
	LastSeen Day // last inspection, for farms
	NextSeen Day
	Parallel []string // crops grown organic and not organic at the same time
}

func (s *Service) operatorRow(tx *store.Tx, o Operator) OperatorRow {
	r := OperatorRow{Operator: o, Problem: "no certificate is on file"}
	for _, c := range s.certificates.List(tx, func(c Certificate) bool { return c.OperatorID == o.ID }) {
		p := CertProblem(c, Today())
		switch {
		case p == "":
			r.Until, r.Problem = max(r.Until, c.Expires), ""
		case r.Until == "" && (c.Status != CertRefused || r.Problem == "no certificate is on file"):
			r.Problem = p
		}
	}
	if o.Kind == "supplier" {
		return r
	}
	states := map[string]map[string]bool{}
	for _, f := range s.fields.List(tx, func(f Field) bool { return f.OperatorID == o.ID && f.Active }) {
		r.Fields++
		r.Area += f.Area
		for _, p := range s.fieldRow(tx, f).Growing {
			name := p.Commodity.Label()
			if states[name] == nil {
				states[name] = map[string]bool{}
			}
			states[name][p.State] = true
		}
	}
	for name, seen := range states {
		if len(seen) > 1 {
			r.Parallel = append(r.Parallel, name)
		}
	}
	sort.Strings(r.Parallel)
	begin := DayOf(o.CreatedAt)
	for _, i := range s.inspections.List(tx, func(i Inspection) bool { return i.OperatorID == o.ID }) {
		r.LastSeen = max(r.LastSeen, i.Day)
	}
	if r.LastSeen != "" {
		begin = r.LastSeen
	}
	if r.Fields > 0 {
		r.NextSeen = begin.AddMonths(int(s.rules(tx).InspectionMonths))
	}
	return r
}

// Operators lists farms and suppliers.
func (s *Service) Operators() ([]OperatorRow, error) {
	return read(s, func(tx *store.Tx) ([]OperatorRow, error) {
		var out []OperatorRow
		for _, o := range s.operators.List(tx, nil) {
			out = append(out, s.operatorRow(tx, o))
		}
		return out, nil
	})
}

// Operator returns one farm or supplier.
func (s *Service) Operator(id int64) (OperatorRow, error) {
	return read(s, func(tx *store.Tx) (OperatorRow, error) {
		o, err := s.operators.Get(tx, id)
		if err != nil {
			return OperatorRow{}, err
		}
		return s.operatorRow(tx, o), nil
	})
}

// Proof answers whether an operator may deliver a product with a claim today.
func (s *Service) Proof(operator, commodity string) (o Operator, c Commodity, cert Certificate, claim, problem string, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		var ok bool
		if o, ok = s.operators.First(tx, func(o Operator) bool { return same(o.Code, operator) }); !ok {
			return store.ErrNotFound
		}
		if c, ok = s.commodities.First(tx, func(c Commodity) bool { return same(c.Code, commodity) }); !ok {
			return store.ErrNotFound
		}
		cert, claim, problem = s.certFor(tx, o.ID, c.ID, Today())
		return nil
	})
	return o, c, cert, claim, problem, err
}

// FindField looks up a field by farm and code, and an input by code.
func (s *Service) FindField(farm, field, input string) (fieldID, inputID int64, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		o, ok := s.operators.First(tx, func(o Operator) bool { return same(o.Code, farm) })
		if !ok {
			return fault.Invalid("farm", "There is no farm %q.", farm)
		}
		f, ok := s.fields.First(tx, func(f Field) bool { return f.OperatorID == o.ID && same(f.Code, field) })
		if !ok {
			return fault.Invalid("field", "There is no field %q on this farm.", field)
		}
		i, ok := s.inputs.First(tx, func(i Input) bool { return same(i.Code, input) })
		if !ok {
			return fault.Invalid("input", "There is no input %q.", input)
		}
		fieldID, inputID = f.ID, i.ID
		return nil
	})
	return fieldID, inputID, err
}

// InspectionRow is an inspection with its farm.
type InspectionRow struct {
	Inspection Inspection
	Operator   Operator
}

// Inspections lists the inspections, the newest first.
func (s *Service) Inspections() ([]InspectionRow, error) {
	return read(s, func(tx *store.Tx) ([]InspectionRow, error) {
		var out []InspectionRow
		for _, i := range s.inspections.List(tx, nil) {
			o, _ := s.operators.Get(tx, i.OperatorID)
			out = append(out, InspectionRow{i, o})
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Inspection.Day > out[j].Inspection.Day })
		return out, nil
	})
}

// Inspection returns one inspection.
func (s *Service) Inspection(id int64) (InspectionRow, error) {
	return read(s, func(tx *store.Tx) (InspectionRow, error) {
		i, err := s.inspections.Get(tx, id)
		if err != nil {
			return InspectionRow{}, err
		}
		o, err := s.operators.Get(tx, i.OperatorID)
		return InspectionRow{i, o}, err
	})
}

// AddInspection records an inspection.
func (s *Service) AddInspection(actor string, i Inspection) (int64, error) {
	return s.change(actor, "recorded", "inspection", func(tx *store.Tx) (int64, string, error) {
		o, err := s.operators.Get(tx, i.OperatorID)
		if err != nil {
			return 0, "", fault.Invalid("operator", "Choose the farm or company.")
		}
		if i.Day > Today() {
			return 0, "", fault.Invalid("day", "The day is in the future.")
		}
		if i.Result != "ok" && (i.Text == "" || i.Due == "") {
			return 0, "", fault.Invalid("due", "A deviation needs a description and a day by which it is corrected.")
		}
		if i.Due != "" && i.Due < i.Day {
			return 0, "", fault.Invalid("due", "The correction cannot be due before the inspection.")
		}
		err = s.inspections.Insert(tx, &i)
		return i.ID, fmt.Sprintf("%s, %s on %s: %s. %s", o.Label(), i.Kind, i.Day, i.Result, i.Text), err
	})
}

// FixInspection records the correction of a deviation.
func (s *Service) FixInspection(actor string, id int64, fix string) error {
	_, err := s.change(actor, "corrected", "inspection", func(tx *store.Tx) (int64, string, error) {
		i, err := s.inspections.Get(tx, id)
		if err != nil {
			return 0, "", err
		}
		if !i.Open() {
			return 0, "", fault.Invalid("", "There is no open deviation.")
		}
		i.Fix, i.FixBy = fix, actor
		err = s.inspections.Update(tx, &i)
		return id, fix, err
	})
	return err
}

// CloseInspection confirms the correction.
func (s *Service) CloseInspection(actor string, id int64, check string) error {
	_, err := s.change(actor, "closed", "inspection", func(tx *store.Tx) (int64, string, error) {
		i, err := s.inspections.Get(tx, id)
		if err != nil {
			return 0, "", err
		}
		if !i.Open() || i.FixBy == "" {
			return 0, "", fault.Invalid("", "There is no correction to confirm.")
		}
		if err := s.otherPerson(tx, actor, i.FixBy, "recorded this correction"); err != nil {
			return 0, "", err
		}
		i.ClosedBy, i.Check = actor, check
		err = s.inspections.Update(tx, &i)
		return id, check, err
	})
	return err
}

// Board is what needs attention today.
type Board struct {
	Settings    Settings
	Nothing     bool
	Bad         []OperatorRow // active, without a valid certificate
	Ending      []OperatorRow
	Unverified  []CertRow
	Blocked     []LotRow
	Tell        []SaleRow
	Problems    []UseRow // problems with inputs in the last 12 months
	Due         []OperatorRow
	Deviations  []InspectionRow
	Turning     []FieldRow // become organic soon
	OrganicArea float64
	TotalArea   float64
	Parallel    []OperatorRow
}

// UseRow is an input used on a field.
type UseRow struct {
	Use      ApplicationRow
	Field    Field
	Operator Operator
}

// Board collects the open points.
func (s *Service) Board() (Board, error) {
	return read(s, func(tx *store.Tx) (Board, error) {
		today := Today()
		b := Board{Settings: s.rules(tx), Nothing: s.operators.Count(tx, nil) == 0}
		limit := today.Add(int(b.Settings.WarnDays))
		for _, o := range s.operators.List(tx, func(o Operator) bool { return o.Active }) {
			r := s.operatorRow(tx, o)
			if r.Problem != "" {
				b.Bad = append(b.Bad, r)
			} else if r.Until <= limit {
				b.Ending = append(b.Ending, r)
			}
			if r.NextSeen != "" && r.NextSeen <= today.Add(30) {
				b.Due = append(b.Due, r)
			}
			if len(r.Parallel) > 0 {
				b.Parallel = append(b.Parallel, r)
			}
		}
		for _, c := range s.certificates.List(tx, func(c Certificate) bool { return c.Status == CertEntered }) {
			b.Unverified = append(b.Unverified, s.certRow(tx, c))
		}
		for _, l := range s.lots.List(tx, func(l Lot) bool { return l.Blocked }) {
			b.Blocked = append(b.Blocked, s.lotRow(tx, l))
		}
		for _, m := range s.moves.List(tx, func(m Move) bool { return m.Kind == MoveSale }) {
			if l, _ := s.lots.Get(tx, m.LotID); badSale(m, l) {
				b.Tell = append(b.Tell, SaleRow{m, s.lotRow(tx, l), true})
			}
		}
		for _, a := range s.applications.List(tx, func(a Application) bool { return a.Problem != "" && a.Day > today.AddMonths(-12) }) {
			i, _ := s.inputs.Get(tx, a.InputID)
			f, _ := s.fields.Get(tx, a.FieldID)
			o, _ := s.operators.Get(tx, f.OperatorID)
			b.Problems = append(b.Problems, UseRow{ApplicationRow{a, i}, f, o})
		}
		for _, i := range s.inspections.List(tx, Inspection.Open) {
			o, _ := s.operators.Get(tx, i.OperatorID)
			b.Deviations = append(b.Deviations, InspectionRow{i, o})
		}
		for _, f := range s.fields.List(tx, func(f Field) bool { return f.Active }) {
			r := s.fieldRow(tx, f)
			b.TotalArea += f.Area
			if r.State() == Organic {
				b.OrganicArea += f.Area
			} else if r.Clock != "" && r.AnnualFrom <= today.Add(180) {
				b.Turning = append(b.Turning, r)
			}
		}
		return b, nil
	})
}

// BalanceRow is the mass balance of one product in one state.
//
// Closing stock = opening stock + bought + harvested + made - used - sold -
// lost. Sold with claim must never be more than what came in with that claim.
type BalanceRow struct {
	Commodity                                                     Commodity
	Claim                                                         string
	Opening, Bought, Harvested, Made, Used, Sold, SoldLower, Lost float64
	Closing                                                       float64
	Yield                                                         float64 // of made lots of this product: output / input x 100
	input                                                         float64
}

// Balance computes the mass balance of a period in kg. Lots count in their
// present state, so a downgraded lot moves to another row. Blocked lots count
// with their claim.
func (s *Service) Balance(from, to Day) ([]BalanceRow, error) {
	return read(s, func(tx *store.Tx) ([]BalanceRow, error) {
		type key struct {
			commodity int64
			claim     string
		}
		rows := map[key]*BalanceRow{}
		for _, l := range s.lots.List(tx, func(l Lot) bool { return l.Day <= to }) {
			k := key{l.CommodityID, l.Claim}
			r := rows[k]
			if r == nil {
				r = &BalanceRow{Claim: l.Claim}
				r.Commodity, _ = s.commodities.Get(tx, l.CommodityID)
				rows[k] = r
			}
			switch {
			case l.Day < from:
				r.Opening += l.Quantity
			case l.Kind == LotBought:
				r.Bought += l.Quantity
			case l.Kind == LotHarvest:
				r.Harvested += l.Quantity
			default:
				r.Made += l.Quantity
				r.input += l.Other
				for _, m := range s.moves.List(tx, func(m Move) bool { return m.IntoLot == l.ID }) {
					r.input += m.Quantity
				}
			}
			for _, m := range s.moves.List(tx, func(m Move) bool { return m.LotID == l.ID && m.Day <= to }) {
				switch {
				case m.Day < from:
					r.Opening -= m.Quantity
				case m.Kind == MoveUse:
					r.Used += m.Quantity
				case m.Kind == MoveLoss:
					r.Lost += m.Quantity
				case m.Claim == l.Claim:
					r.Sold += m.Quantity
				default:
					r.SoldLower += m.Quantity
				}
			}
		}
		out := make([]BalanceRow, 0, len(rows))
		for _, r := range rows {
			r.Closing = r.Opening + r.Bought + r.Harvested + r.Made - r.Used - r.Sold - r.SoldLower - r.Lost
			if r.input > 0 {
				r.Yield = r.Made / r.input * 100
			}
			out = append(out, *r)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].Commodity.Code != out[j].Commodity.Code {
				return out[i].Commodity.Code < out[j].Commodity.Code
			}
			return rank(out[i].Claim) > rank(out[j].Claim)
		})
		return out, nil
	})
}

// YieldRow compares the harvest of a crop with its plausible limit.
type YieldRow struct {
	PlantingRow
	Share float64 // percent of the highest plausible yield
}

// Yields lists the crops sown in a period with their harvest.
func (s *Service) Yields(from, to Day) ([]YieldRow, error) {
	return read(s, func(tx *store.Tx) ([]YieldRow, error) {
		var out []YieldRow
		for _, p := range s.plantings.List(tx, func(p Planting) bool { return p.Sown <= to && (p.Ended == "" || p.Ended >= from) }) {
			r := YieldRow{PlantingRow: s.plantingRow(tx, p)}
			if r.Commodity.MaxYield > 0 {
				r.Share = r.PerHa() / r.Commodity.MaxYield * 100
			}
			out = append(out, r)
		}
		return out, nil
	})
}
