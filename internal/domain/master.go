package domain

import (
	"fmt"
	"sort"
	"strings"

	"zenvosoft.com/organic-certification-tracker/internal/platform/audit"
	"zenvosoft.com/organic-certification-tracker/internal/platform/fault"
	"zenvosoft.com/organic-certification-tracker/internal/platform/store"
)

// change runs one state change and writes its line in the audit trail in the
// same transaction.
func (s *Service) change(actor, action, entity string, do func(tx *store.Tx) (id int64, detail string, err error)) (id int64, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		n, detail, err := do(tx)
		if err != nil {
			return err
		}
		id = n
		return s.log.Add(tx, actor, action, entity, id, detail)
	})
	return id, err
}

// put adds a record without an ID and replaces one that has an ID.
func put[T any, P store.Row[T]](tx *store.Tx, t *store.Table[T, P], v *T) error {
	if P(v).GetMeta().ID == 0 {
		return t.Insert(tx, v)
	}
	return t.Update(tx, v)
}

func read[T any](s *Service, get func(tx *store.Tx) (T, error)) (out T, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out, err = get(tx)
		return err
	})
	return out, err
}

func (s *Service) rules(tx *store.Tx) Settings {
	if v, ok := s.settings.First(tx, nil); ok {
		return v
	}
	return defaults()
}

// Settings returns the rules of the site.
func (s *Service) Settings() (Settings, error) {
	return read(s, func(tx *store.Tx) (Settings, error) { return s.rules(tx), nil })
}

// SaveSettings replaces the rules of the site.
func (s *Service) SaveSettings(actor string, v Settings) error {
	_, err := s.change(actor, "changed", "settings", func(tx *store.Tx) (int64, string, error) {
		if old, ok := s.settings.First(tx, nil); ok {
			v.Meta = old.Meta
		}
		err := put(tx, s.settings, &v)
		return v.ID, fmt.Sprintf("Warn %d days before, inspection every %d months, manure %g kg N/ha, organic share %g %%, second person %t", v.WarnDays, v.InspectionMonths, v.ManureN, v.OrganicShare, v.SecondPerson), err
	})
	return err
}

func (s *Service) otherPerson(tx *store.Tx, actor, author, what string) error {
	if s.rules(tx).SecondPerson && actor == author {
		return fault.Invalid("", "You %s yourself. Another person must confirm it.", what)
	}
	return nil
}

// History returns the audit trail of one record.
func (s *Service) History(entity string, id int64) []audit.Entry {
	out, _ := read(s, func(tx *store.Tx) ([]audit.Entry, error) { return s.log.For(tx, entity, id), nil })
	return out
}

// Standards lists the conversion rules.
func (s *Service) Standards() ([]Standard, error) {
	return read(s, func(tx *store.Tx) ([]Standard, error) { return s.standards.List(tx, nil), nil })
}

// Standard returns one standard.
func (s *Service) Standard(id int64) (Standard, error) {
	return read(s, func(tx *store.Tx) (Standard, error) { return s.standards.Get(tx, id) })
}

// SaveStandard adds or changes conversion rules. Lots that exist keep their
// state.
func (s *Service) SaveStandard(actor string, x Standard) (int64, error) {
	return s.change(actor, "saved", "standard", func(tx *store.Tx) (int64, string, error) {
		if _, dup := s.standards.First(tx, func(o Standard) bool { return same(o.Code, x.Code) && o.ID != x.ID }); dup {
			return 0, "", fault.Invalid("code", "Standard %s already exists.", x.Code)
		}
		err := put(tx, s.standards, &x)
		return x.ID, fmt.Sprintf("%s: annual %d months, before sowing %t, perennial %d months, in conversion after %d months. %s", x.Code, x.AnnualMonths, x.BeforeSowing, x.PerennialMonths, x.InConversion, x.Basis), err
	})
}

// LoadStandards adds two usual sets of rules to an empty list. The user has
// to compare them with the present text of the law.
func (s *Service) LoadStandards(actor string) error {
	_, err := s.change(actor, "loaded examples", "standard", func(tx *store.Tx) (int64, string, error) {
		if s.standards.Count(tx, nil) > 0 {
			return 0, "", fault.Invalid("", "There are standards already.")
		}
		for _, x := range []Standard{
			{Code: "EU", Name: "European Union", AnnualMonths: 24, BeforeSowing: true, PerennialMonths: 36, InConversion: 12, Basis: "Check: Regulation (EU) 2018/848, Annex II, Part I"},
			{Code: "NOP", Name: "United States", AnnualMonths: 36, PerennialMonths: 36, Basis: "Check: 7 CFR 205.202"},
		} {
			x.Active = true
			if err := s.standards.Insert(tx, &x); err != nil {
				return 0, "", err
			}
		}
		return 0, "EU and NOP", nil
	})
	return err
}

// Commodities lists crops and products.
func (s *Service) Commodities() ([]Commodity, error) {
	return read(s, func(tx *store.Tx) ([]Commodity, error) { return s.commodities.List(tx, nil), nil })
}

// Commodity returns one crop or product.
func (s *Service) Commodity(id int64) (Commodity, error) {
	return read(s, func(tx *store.Tx) (Commodity, error) { return s.commodities.Get(tx, id) })
}

// SaveCommodity adds or changes a crop or product.
func (s *Service) SaveCommodity(actor string, x Commodity) (int64, error) {
	return s.change(actor, "saved", "commodity", func(tx *store.Tx) (int64, string, error) {
		if _, dup := s.commodities.First(tx, func(o Commodity) bool { return same(o.Code, x.Code) && o.ID != x.ID }); dup {
			return 0, "", fault.Invalid("code", "Code %s already exists.", x.Code)
		}
		if !x.Crop && (x.Perennial || x.MaxYield > 0) {
			return 0, "", fault.Invalid("crop", "Perennial and yield are only for crops.")
		}
		err := put(tx, s.commodities, &x)
		return x.ID, fmt.Sprintf("%s, crop %t, perennial %t, up to %g kg/ha, active %t", x.Label(), x.Crop, x.Perennial, x.MaxYield, x.Active), err
	})
}

// Inputs lists the substances.
func (s *Service) Inputs() ([]Input, error) {
	return read(s, func(tx *store.Tx) ([]Input, error) { return s.inputs.List(tx, nil), nil })
}

// Input returns one substance.
func (s *Service) Input(id int64) (Input, error) {
	return read(s, func(tx *store.Tx) (Input, error) { return s.inputs.Get(tx, id) })
}

// SaveInput adds or changes a substance.
func (s *Service) SaveInput(actor string, x Input) (int64, error) {
	return s.change(actor, "saved", "input", func(tx *store.Tx) (int64, string, error) {
		if _, dup := s.inputs.First(tx, func(o Input) bool { return same(o.Code, x.Code) && o.ID != x.ID }); dup {
			return 0, "", fault.Invalid("code", "Input %s already exists.", x.Code)
		}
		if x.Kind == "manure" && x.Nitrogen == 0 {
			return 0, "", fault.Invalid("nitrogen", "Enter the nitrogen content. Without it the yearly limit cannot be checked.")
		}
		err := put(tx, s.inputs, &x)
		return x.ID, fmt.Sprintf("%s: %s, basis %s, N %g %%, active %t", x.Label(), x.Status, x.Basis, x.Nitrogen, x.Active), err
	})
}

// SaveOperator adds or changes a farm or supplier.
func (s *Service) SaveOperator(actor string, x Operator) (int64, error) {
	return s.change(actor, "saved", "operator", func(tx *store.Tx) (int64, string, error) {
		if _, dup := s.operators.First(tx, func(o Operator) bool { return same(o.Code, x.Code) && o.ID != x.ID }); dup {
			return 0, "", fault.Invalid("code", "Code %s already exists.", x.Code)
		}
		if x.Kind == "own" {
			if _, dup := s.operators.First(tx, func(o Operator) bool { return o.Kind == "own" && o.ID != x.ID }); dup {
				return 0, "", fault.Invalid("kind", "Our own company is already entered.")
			}
		}
		if x.ID != 0 && x.Kind == "supplier" {
			if _, land := s.fields.First(tx, func(f Field) bool { return f.OperatorID == x.ID }); land {
				return 0, "", fault.Invalid("kind", "Fields are kept for this farm, so it cannot become a mere supplier.")
			}
		}
		err := put(tx, s.operators, &x)
		return x.ID, fmt.Sprintf("%s, %s, active %t", x.Label(), Word(OperatorKinds, x.Kind), x.Active), err
	})
}

// CertProblem says why a certificate does not count on a day, or "". The
// first and the last day count.
func CertProblem(c Certificate, on Day) string {
	switch {
	case c.Status == CertEntered:
		return "certificate " + c.Number + " is not verified yet"
	case c.Status == CertRefused:
		return "certificate " + c.Number + " was refused"
	case c.Withdrawn != "" && on >= c.Withdrawn:
		return "certificate " + c.Number + " was withdrawn on " + c.Withdrawn.String()
	case on < c.Issued:
		return "certificate " + c.Number + " begins only on " + c.Issued.String()
	case on > c.Expires:
		return "certificate " + c.Number + " ended on " + c.Expires.String()
	}
	return ""
}

// certFor finds the valid certificate of an operator that names a commodity
// on a day, with the best state. Without one it returns the reason.
func (s *Service) certFor(tx *store.Tx, operator, commodity int64, on Day) (cert Certificate, claim, problem string) {
	claim, problem = Conventional, "no certificate is on file"
	for _, c := range s.certificates.List(tx, func(c Certificate) bool { return c.OperatorID == operator }) {
		if p := CertProblem(c, on); p != "" {
			if cert.ID == 0 && (c.Status != CertRefused || strings.HasPrefix(problem, "no ")) {
				problem = p
			}
			continue
		}
		i, named := s.certItems.First(tx, func(i CertItem) bool { return i.CertificateID == c.ID && i.CommodityID == commodity })
		if !named {
			if cert.ID == 0 {
				problem = "certificate " + c.Number + " does not name this product"
			}
			continue
		}
		if cert.ID == 0 || rank(i.Claim) > rank(claim) {
			cert, claim, problem = c, i.Claim, ""
		}
	}
	return cert, claim, problem
}

// CertRow is a certificate with its names.
type CertRow struct {
	Certificate Certificate
	Operator    Operator
	Standard    Standard
	Problem     string // today
	Items       []CertItemRow
	Files       []Attachment
	Lots        []LotRow
}

// CertItemRow is a commodity on a certificate.
type CertItemRow struct {
	Item      CertItem
	Commodity Commodity
}

func (s *Service) certRow(tx *store.Tx, c Certificate) CertRow {
	r := CertRow{Certificate: c, Problem: CertProblem(c, Today())}
	r.Operator, _ = s.operators.Get(tx, c.OperatorID)
	r.Standard, _ = s.standards.Get(tx, c.StandardID)
	for _, i := range s.certItems.List(tx, func(i CertItem) bool { return i.CertificateID == c.ID }) {
		x, _ := s.commodities.Get(tx, i.CommodityID)
		r.Items = append(r.Items, CertItemRow{i, x})
	}
	return r
}

// Certificates lists the certificates, the earliest end first.
func (s *Service) Certificates() ([]CertRow, error) {
	return read(s, func(tx *store.Tx) ([]CertRow, error) {
		var out []CertRow
		for _, c := range s.certificates.List(tx, nil) {
			out = append(out, s.certRow(tx, c))
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Certificate.Expires < out[j].Certificate.Expires })
		return out, nil
	})
}

// Certificate returns one certificate with the lots that rest on it.
func (s *Service) Certificate(id int64) (CertRow, error) {
	return read(s, func(tx *store.Tx) (CertRow, error) {
		c, err := s.certificates.Get(tx, id)
		if err != nil {
			return CertRow{}, err
		}
		r := s.certRow(tx, c)
		r.Files = s.attachments.List(tx, func(a Attachment) bool { return a.CertificateID == id })
		for _, l := range s.lots.List(tx, func(l Lot) bool { return l.CertificateID == id }) {
			r.Lots = append(r.Lots, s.lotRow(tx, l))
		}
		return r, nil
	})
}

// AddCertificate enters a certificate. It counts after another person has
// verified it.
func (s *Service) AddCertificate(actor string, c Certificate) (int64, error) {
	return s.change(actor, "entered", "certificate", func(tx *store.Tx) (int64, string, error) {
		o, err := s.operators.Get(tx, c.OperatorID)
		if err != nil {
			return 0, "", fault.Invalid("operator", "Choose the holder.")
		}
		if _, err := s.standards.Get(tx, c.StandardID); err != nil {
			return 0, "", fault.Invalid("standard", "Choose a standard.")
		}
		if c.Expires < c.Issued {
			return 0, "", fault.Invalid("expires", "The certificate ends before it begins.")
		}
		if _, dup := s.certificates.First(tx, func(x Certificate) bool {
			return x.OperatorID == c.OperatorID && same(x.Number, c.Number) && x.Issued == c.Issued
		}); dup {
			return 0, "", fault.Invalid("number", "This certificate is already entered.")
		}
		c.Status, c.EnteredBy = CertEntered, actor
		err = s.certificates.Insert(tx, &c)
		return c.ID, fmt.Sprintf("%s of %s by %s, %s to %s", c.Number, o.Label(), c.Body, c.Issued, c.Expires), err
	})
}

// SetCertItem names a commodity on a certificate that is not verified yet. An
// empty claim takes the commodity off.
func (s *Service) SetCertItem(actor string, id, commodity int64, claim string) error {
	_, err := s.change(actor, "product on certificate", "certificate", func(tx *store.Tx) (int64, string, error) {
		c, err := s.certificates.Get(tx, id)
		if err != nil {
			return 0, "", err
		}
		if c.Status != CertEntered {
			return 0, "", fault.Invalid("", "The certificate is %s. Enter a changed certificate as a new one.", c.Status)
		}
		x, err := s.commodities.Get(tx, commodity)
		if err != nil {
			return 0, "", fault.Invalid("commodity", "Choose a product.")
		}
		i, exists := s.certItems.First(tx, func(i CertItem) bool { return i.CertificateID == id && i.CommodityID == commodity })
		if claim == "" {
			if !exists {
				return 0, "", fault.Invalid("", "The product is not on the certificate.")
			}
			return id, "Removed " + x.Label(), s.certItems.Delete(tx, i.ID)
		}
		i.CertificateID, i.CommodityID, i.Claim = id, commodity, claim
		if c.EnteredBy != actor { // who changed it last must not verify it
			c.EnteredBy = actor
			if err := s.certificates.Update(tx, &c); err != nil {
				return 0, "", err
			}
		}
		err = put(tx, s.certItems, &i)
		return id, x.Label() + ": " + Word(Claims, claim), err
	})
	return err
}

// VerifyCertificate records the comparison with the register of the control
// body or authority.
func (s *Service) VerifyCertificate(actor string, id int64, genuine bool, how string) error {
	action := "refused"
	if genuine {
		action = "verified"
	}
	_, err := s.change(actor, action, "certificate", func(tx *store.Tx) (int64, string, error) {
		c, err := s.certificates.Get(tx, id)
		if err != nil {
			return 0, "", err
		}
		if c.Status != CertEntered {
			return 0, "", fault.Invalid("", "The certificate is already %s.", c.Status)
		}
		if err := s.otherPerson(tx, actor, c.EnteredBy, "entered this certificate"); err != nil {
			return 0, "", err
		}
		c.Status, c.VerifiedBy, c.VerifiedHow = CertRefused, actor, how
		if genuine {
			if _, any := s.certItems.First(tx, func(i CertItem) bool { return i.CertificateID == id }); !any {
				return 0, "", fault.Invalid("", "Name the products of the certificate first.")
			}
			c.Status = CertVerified
		}
		err = s.certificates.Update(tx, &c)
		return id, c.Number + ": " + how, err
	})
	return err
}

// WithdrawCertificate ends a certificate early. Lots taken in since that day
// under this certificate are blocked, with everything made from them.
func (s *Service) WithdrawCertificate(actor string, id int64, from Day, reason string) (blocked int, err error) {
	_, err = s.change(actor, "withdrawn", "certificate", func(tx *store.Tx) (int64, string, error) {
		c, err := s.certificates.Get(tx, id)
		if err != nil {
			return 0, "", err
		}
		if c.Status != CertVerified {
			return 0, "", fault.Invalid("", "Only a verified certificate can be withdrawn.")
		}
		if from > Today() || from < c.Issued {
			return 0, "", fault.Invalid("since", "The day must lie between the issue of the certificate and today.")
		}
		c.Status, c.Withdrawn, c.Reason = CertWithdrawn, from, reason
		if err := s.certificates.Update(tx, &c); err != nil {
			return 0, "", err
		}
		for _, l := range s.lots.List(tx, func(l Lot) bool { return l.CertificateID == id && l.Day >= from }) {
			if _, _, problem := s.certFor(tx, l.OperatorID, l.CommodityID, l.Day); problem == "" {
				continue // another valid certificate covers the lot
			}
			n, err := s.block(tx, l, "Certificate "+c.Number+" withdrawn: "+reason)
			if err != nil {
				return 0, "", err
			}
			blocked += n
		}
		return id, fmt.Sprintf("%s not valid from %s: %s. Lots blocked %d", c.Number, from, reason, blocked), nil
	})
	return blocked, err
}

// block stops a lot and every lot made from it. Lots without a claim stay
// free, because nothing is promised about them.
func (s *Service) block(tx *store.Tx, l Lot, problem string) (n int, err error) {
	l, err = s.lots.Get(tx, l.ID)
	if err != nil || l.Claim == Conventional {
		return 0, err
	}
	if !l.Blocked {
		n++
	}
	l.Blocked, l.Problem = true, problem
	if err := s.lots.Update(tx, &l); err != nil {
		return n, err
	}
	next := map[int64]bool{}
	for _, m := range s.moves.List(tx, func(m Move) bool { return m.LotID == l.ID && m.Kind == MoveUse }) {
		next[m.IntoLot] = true
	}
	for id := range next {
		made, err := s.lots.Get(tx, id)
		if err != nil {
			return n, err
		}
		k, err := s.block(tx, made, "Contains lot "+l.Code+". "+problem)
		if err != nil {
			return n, err
		}
		n += k
	}
	return n, nil
}
