package domain

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"zenvosoft.com/organic-certification-tracker/internal/platform/fault"
	"zenvosoft.com/organic-certification-tracker/internal/platform/store"
)

const tiny = 1e-6 // kg, for sums of decimal numbers

// LotRow is a lot with its names and what is left of it.
type LotRow struct {
	Lot       Lot
	Commodity Commodity
	Operator  Operator
	Left      float64
}

// left is the quantity that has not been sold, used or lost.
func (s *Service) left(tx *store.Tx, l Lot) float64 {
	q := l.Quantity
	for _, m := range s.moves.List(tx, func(m Move) bool { return m.LotID == l.ID }) {
		q -= m.Quantity
	}
	return math.Round(q*1000) / 1000
}

func (s *Service) lotRow(tx *store.Tx, l Lot) LotRow {
	r := LotRow{Lot: l, Left: s.left(tx, l)}
	r.Commodity, _ = s.commodities.Get(tx, l.CommodityID)
	r.Operator, _ = s.operators.Get(tx, l.OperatorID)
	return r
}

// Lots lists the lots, the newest first.
func (s *Service) Lots() ([]LotRow, error) {
	return read(s, func(tx *store.Tx) ([]LotRow, error) {
		var out []LotRow
		for _, l := range s.lots.List(tx, nil) {
			out = append(out, s.lotRow(tx, l))
		}
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].Lot.Day != out[j].Lot.Day {
				return out[i].Lot.Day > out[j].Lot.Day
			}
			return out[i].Lot.ID > out[j].Lot.ID
		})
		return out, nil
	})
}

// Buy takes a delivery in. The claim on the delivery note must be proven by a
// certificate of the supplier that is valid on that day and names the
// product. If it is not, the lot is blocked.
func (s *Service) Buy(actor string, l Lot) (Lot, error) {
	_, err := s.change(actor, "bought", "lot", func(tx *store.Tx) (int64, string, error) {
		o, err := s.operators.Get(tx, l.OperatorID)
		if err != nil || !o.Active || o.Kind == "own" {
			return 0, "", fault.Invalid("operator", "Choose a supplier.")
		}
		c, err := s.commodities.Get(tx, l.CommodityID)
		if err != nil || !c.Active {
			return 0, "", fault.Invalid("commodity", "Choose a product.")
		}
		if l.Day > Today() {
			return 0, "", fault.Invalid("day", "The day is in the future.")
		}
		if err := s.freeCode(tx, l.Code); err != nil {
			return 0, "", err
		}
		l.Kind, l.By = LotBought, actor
		var problems []string
		if l.Claim != Conventional {
			cert, claim, problem := s.certFor(tx, o.ID, c.ID, l.Day)
			l.CertificateID = cert.ID
			switch {
			case problem != "":
				problems = append(problems, problem)
			case rank(claim) < rank(l.Claim):
				problems = append(problems, "certificate "+cert.Number+" names the product only as: "+Word(Claims, claim))
			}
			if o.NeedTC && l.TC == "" {
				problems = append(problems, "the transaction or import certificate is missing")
			}
			if l.TC != "" {
				if x, dup := s.lots.First(tx, func(x Lot) bool { return x.OperatorID == o.ID && same(x.TC, l.TC) }); dup {
					problems = append(problems, "transaction certificate "+l.TC+" was already used for lot "+x.Code)
				}
			}
		}
		l.Problem = strings.Join(problems, "; ")
		l.Blocked = l.Problem != ""
		err = s.lots.Insert(tx, &l)
		return l.ID, fmt.Sprintf("%s: %g kg of %s from %s, %s. %s", l.Code, l.Quantity, c.Label(), o.Label(), Word(Claims, l.Claim), l.Problem), err
	})
	return l, err
}

// AddTC stores the number of a transaction certificate that came later.
func (s *Service) AddTC(actor string, id int64, number string) error {
	_, err := s.change(actor, "transaction certificate", "lot", func(tx *store.Tx) (int64, string, error) {
		l, err := s.lots.Get(tx, id)
		if err != nil {
			return 0, "", err
		}
		if l.Kind != LotBought || l.TC != "" {
			return 0, "", fault.Invalid("", "A number is already on file, or the lot was not bought.")
		}
		if x, dup := s.lots.First(tx, func(x Lot) bool { return x.OperatorID == l.OperatorID && same(x.TC, number) }); dup {
			return 0, "", fault.Invalid("tc", "This certificate was already used for lot %s.", x.Code)
		}
		l.TC = number
		err = s.lots.Update(tx, &l)
		return id, number, err
	})
	return err
}

// Decide ends the block of a lot. "release" needs valid papers for bought
// lots and free ingredients for made lots. "downgrade" takes the claim away
// from the lot and from everything made from it.
func (s *Service) Decide(actor string, id int64, release bool, reason string) error {
	action := "downgraded"
	if release {
		action = "released"
	}
	_, err := s.change(actor, action, "lot", func(tx *store.Tx) (int64, string, error) {
		l, err := s.lots.Get(tx, id)
		if err != nil {
			return 0, "", err
		}
		if release {
			if !l.Blocked {
				return 0, "", fault.Invalid("", "The lot is not blocked.")
			}
			if err := s.otherPerson(tx, actor, l.By, "recorded this lot"); err != nil {
				return 0, "", err
			}
			if err := s.mayRelease(tx, &l); err != nil {
				return 0, "", err
			}
			l.Blocked, l.DecidedBy, l.Decision = false, actor, reason
			return id, l.Code + ": " + reason, s.lots.Update(tx, &l)
		}
		if l.Claim == Conventional {
			return 0, "", fault.Invalid("", "The lot has no organic claim.")
		}
		n, err := s.downgrade(tx, l, actor, reason)
		return id, fmt.Sprintf("%s: %s. Lots without claim now: %d", l.Code, reason, n), err
	})
	return err
}

func (s *Service) mayRelease(tx *store.Tx, l *Lot) error {
	switch l.Kind {
	case LotMade:
		for _, m := range s.moves.List(tx, func(m Move) bool { return m.IntoLot == l.ID }) {
			if x, _ := s.lots.Get(tx, m.LotID); x.Blocked {
				return fault.Invalid("", "Lot %s in it is still blocked. Decide on that lot first.", x.Code)
			}
		}
		return nil
	case LotHarvest:
		p, err := s.plantings.Get(tx, l.PlantingID)
		if err != nil {
			return err
		}
		r := s.plantingRow(tx, p)
		st, _ := s.standards.Get(tx, r.Field.StandardID)
		if state := FieldState(st, s.clock(tx, r.Field, l.Day), r.Commodity.Perennial, p.Sown, l.Day); rank(state) < rank(l.Claim) {
			return fault.Invalid("", "By the field record the harvest was: %s. The lot can only be downgraded.", Word(Claims, state))
		}
	}
	cert, claim, problem := s.certFor(tx, l.OperatorID, l.CommodityID, l.Day)
	if problem == "" && rank(claim) < rank(l.Claim) {
		problem = "certificate " + cert.Number + " names the product only as: " + Word(Claims, claim)
	}
	if problem != "" {
		return fault.Invalid("", "The lot cannot be released, for %s there is no proof: %s.", l.Day, problem)
	}
	if o, _ := s.operators.Get(tx, l.OperatorID); l.Kind == LotBought && o.NeedTC && l.TC == "" {
		return fault.Invalid("", "Enter the transaction or import certificate first.")
	}
	l.CertificateID = cert.ID
	return nil
}

func (s *Service) downgrade(tx *store.Tx, l Lot, actor, reason string) (n int, err error) {
	if l, err = s.lots.Get(tx, l.ID); err != nil || l.Claim == Conventional {
		return 0, err
	}
	l.Claim, l.Blocked, l.DecidedBy, l.Decision = Conventional, false, actor, reason
	if err := s.lots.Update(tx, &l); err != nil {
		return 0, err
	}
	n = 1
	for _, m := range s.moves.List(tx, func(m Move) bool { return m.LotID == l.ID && m.Kind == MoveUse }) {
		made, err := s.lots.Get(tx, m.IntoLot)
		if err != nil {
			return n, err
		}
		k, err := s.downgrade(tx, made, actor, "Contains lot "+l.Code+": "+reason)
		if err != nil {
			return n, err
		}
		n += k
	}
	return n, nil
}

// take checks that a quantity can leave a lot on a day.
func (s *Service) take(tx *store.Tx, l Lot, q float64, day Day) error {
	if day < l.Day || day > Today() {
		return fault.Invalid("day", "The day must lie between the arrival of lot %s (%s) and today.", l.Code, l.Day)
	}
	if left := s.left(tx, l); q > left+tiny {
		return fault.Invalid("quantity", "Only %g kg of lot %s are left.", left, l.Code)
	}
	return nil
}

// Sell records a delivery to a customer. A claim needs the same state of the
// lot and a certificate of this company that names the product.
func (s *Service) Sell(actor string, m Move) error {
	_, err := s.change(actor, "sold", "lot", func(tx *store.Tx) (int64, string, error) {
		l, err := s.lots.Get(tx, m.LotID)
		if err != nil {
			return 0, "", err
		}
		if err := s.take(tx, l, m.Quantity, m.Day); err != nil {
			return 0, "", err
		}
		if m.Claim != Conventional {
			if l.Blocked {
				return 0, "", fault.Invalid("claim", "The lot is blocked: %s", l.Problem)
			}
			if rank(m.Claim) > rank(l.Claim) {
				return 0, "", fault.Invalid("claim", "The lot is: %s. It cannot be sold as: %s.", Word(Claims, l.Claim), Word(Claims, m.Claim))
			}
			own, ok := s.operators.First(tx, func(o Operator) bool { return o.Kind == "own" })
			if !ok {
				return 0, "", fault.Invalid("claim", "Enter our own company with its certificate first.")
			}
			cert, claim, problem := s.certFor(tx, own.ID, l.CommodityID, m.Day)
			if problem == "" && rank(claim) < rank(m.Claim) {
				problem = "certificate " + cert.Number + " names it only as: " + Word(Claims, claim)
			}
			if problem != "" {
				return 0, "", fault.Invalid("claim", "Our own company may not make this claim: %s.", problem)
			}
		}
		m.Kind, m.By = MoveSale, actor
		err = s.moves.Insert(tx, &m)
		return l.ID, fmt.Sprintf("%s: %g kg to %s, %s, as: %s", l.Code, m.Quantity, m.Customer, m.Document, Word(Claims, m.Claim)), err
	})
	return err
}

// Lose records waste, cleaning loss or a difference found at a stock count.
func (s *Service) Lose(actor string, m Move) error {
	_, err := s.change(actor, "loss", "lot", func(tx *store.Tx) (int64, string, error) {
		l, err := s.lots.Get(tx, m.LotID)
		if err != nil {
			return 0, "", err
		}
		if err := s.take(tx, l, m.Quantity, m.Day); err != nil {
			return 0, "", err
		}
		m.Kind, m.By = MoveLoss, actor
		err = s.moves.Insert(tx, &m)
		return l.ID, fmt.Sprintf("%s: %g kg, %s", l.Code, m.Quantity, m.Reason), err
	})
	return err
}

// Part is a quantity of a lot that goes into a process.
type Part struct {
	LotID    int64
	Quantity float64
}

// Make records a process: parts of lots become a new lot.
//
// Organic share = organic kg / (organic kg + in conversion kg + not organic
// kg + other agricultural ingredients kg) x 100. Water and salt do not count
// and must not be entered. With the share of the settings or more the new lot
// is organic. Lots in conversion give "in conversion" only when they are the
// one and only ingredient.
func (s *Service) Make(actor string, l Lot, parts []Part) (Lot, error) {
	_, err := s.change(actor, "processed", "lot", func(tx *store.Tx) (int64, string, error) {
		c, err := s.commodities.Get(tx, l.CommodityID)
		if err != nil || !c.Active {
			return 0, "", fault.Invalid("commodity", "Choose a product.")
		}
		if err := s.freeCode(tx, l.Code); err != nil {
			return 0, "", err
		}
		if len(parts) == 0 {
			return 0, "", fault.Invalid("", "Enter a quantity for at least one lot.")
		}
		var used []string
		total, organic := l.Other, 0.0
		kinds := map[int64]bool{}
		allConversion := l.Other == 0
		for _, p := range parts {
			x, err := s.lots.Get(tx, p.LotID)
			if err != nil {
				return 0, "", err
			}
			if x.Blocked {
				return 0, "", fault.Invalid("", "Lot %s is blocked: %s", x.Code, x.Problem)
			}
			if err := s.take(tx, x, p.Quantity, l.Day); err != nil {
				return 0, "", err
			}
			total += p.Quantity
			if x.Claim == Organic {
				organic += p.Quantity
			}
			kinds[x.CommodityID] = true
			allConversion = allConversion && x.Claim == Conversion
			used = append(used, fmt.Sprintf("%s %g kg", x.Code, p.Quantity))
		}
		if l.Quantity > total+tiny {
			return 0, "", fault.Invalid("quantity", "%g kg cannot come from %g kg. If water or salt was added, enter the output without them.", l.Quantity, total)
		}
		l.Kind, l.By, l.Share, l.Claim = LotMade, actor, organic/total*100, Conventional
		if l.Share+1e-9 >= s.rules(tx).OrganicShare {
			l.Claim = Organic
		} else if allConversion && len(kinds) == 1 {
			l.Claim = Conversion
		}
		if err := s.lots.Insert(tx, &l); err != nil {
			return 0, "", err
		}
		for _, p := range parts {
			if err := s.moves.Insert(tx, &Move{LotID: p.LotID, Kind: MoveUse, Day: l.Day, Quantity: p.Quantity, IntoLot: l.ID, By: actor}); err != nil {
				return 0, "", err
			}
		}
		return l.ID, fmt.Sprintf("%s: %g kg of %s from %s, organic share %.1f %%, %s", l.Code, l.Quantity, c.Label(), strings.Join(used, ", "), l.Share, Word(Claims, l.Claim)), nil
	})
	return l, err
}

// Told records that a customer was informed about a lot that lost its claim
// or was blocked after the sale.
func (s *Service) Told(actor string, move int64, how string) (lot int64, err error) {
	return s.change(actor, "customer informed", "lot", func(tx *store.Tx) (int64, string, error) {
		m, err := s.moves.Get(tx, move)
		if err != nil {
			return 0, "", err
		}
		if l, _ := s.lots.Get(tx, m.LotID); !badSale(m, l) {
			return 0, "", fault.Invalid("", "There is nothing to tell this customer.")
		}
		m.Recall = how
		err = s.moves.Update(tx, &m)
		return m.LotID, m.Customer + ", " + m.Document + ": " + how, err
	})
}

// badSale reports whether goods were sold with a claim that is in doubt now.
func badSale(m Move, l Lot) bool {
	return m.Kind == MoveSale && m.Claim != Conventional && m.Recall == "" && (l.Blocked || rank(m.Claim) > rank(l.Claim))
}

// Node is a step in the trace of a lot.
type Node struct {
	Row      LotRow
	Quantity float64 // moved between this lot and the one above it in the tree
	Field    PlantingRow
	Next     []Node
}

func (s *Service) back(tx *store.Tx, l Lot, q float64) Node {
	n := Node{Row: s.lotRow(tx, l), Quantity: q}
	if l.PlantingID != 0 {
		if p, err := s.plantings.Get(tx, l.PlantingID); err == nil {
			n.Field = s.plantingRow(tx, p)
		}
	}
	for _, m := range s.moves.List(tx, func(m Move) bool { return m.IntoLot == l.ID }) {
		if x, err := s.lots.Get(tx, m.LotID); err == nil {
			n.Next = append(n.Next, s.back(tx, x, m.Quantity))
		}
	}
	return n
}

func (s *Service) forward(tx *store.Tx, l Lot, q float64, sales *[]SaleRow) Node {
	n := Node{Row: s.lotRow(tx, l), Quantity: q}
	for _, m := range s.moves.List(tx, func(m Move) bool { return m.LotID == l.ID }) {
		switch m.Kind {
		case MoveSale:
			*sales = append(*sales, SaleRow{m, n.Row, badSale(m, l)})
		case MoveUse:
			if x, err := s.lots.Get(tx, m.IntoLot); err == nil {
				n.Next = append(n.Next, s.forward(tx, x, m.Quantity, sales))
			}
		}
	}
	return n
}

// SaleRow is a sale with its lot.
type SaleRow struct {
	Move Move
	Row  LotRow
	Bad  bool // the customer must be told
}

// LotView is a lot with its trace in both directions.
type LotView struct {
	Row         LotRow
	Certificate Certificate
	Moves       []Move
	Back        Node
	Forward     Node
	Sales       []SaleRow // of this lot and of everything made from it
	Names       map[int64]string
}

// Lot returns one lot with its trace.
func (s *Service) Lot(id int64) (LotView, error) {
	return read(s, func(tx *store.Tx) (LotView, error) {
		l, err := s.lots.Get(tx, id)
		if err != nil {
			return LotView{}, err
		}
		v := LotView{Row: s.lotRow(tx, l), Names: map[int64]string{}, Moves: s.moves.List(tx, func(m Move) bool { return m.LotID == id })}
		v.Certificate, _ = s.certificates.Get(tx, l.CertificateID)
		v.Back = s.back(tx, l, l.Quantity)
		v.Forward = s.forward(tx, l, l.Quantity, &v.Sales)
		for _, m := range v.Moves {
			if x, err := s.lots.Get(tx, m.IntoLot); err == nil {
				v.Names[x.ID] = x.Code
			}
		}
		return v, nil
	})
}

// Sales lists the sales of a period, the newest first.
func (s *Service) Sales(from, to Day) ([]SaleRow, error) {
	return read(s, func(tx *store.Tx) ([]SaleRow, error) {
		var out []SaleRow
		for _, m := range s.moves.List(tx, func(m Move) bool { return m.Kind == MoveSale && m.Day >= from && m.Day <= to }) {
			l, _ := s.lots.Get(tx, m.LotID)
			out = append(out, SaleRow{m, s.lotRow(tx, l), badSale(m, l)})
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Move.Day > out[j].Move.Day })
		return out, nil
	})
}
