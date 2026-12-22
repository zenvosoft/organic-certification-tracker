// Package domain holds the records of organic supply: certificates of
// suppliers, field histories with their conversion, lots and mass balance.
package domain

import (
	"strings"

	"zenvosoft.com/organic-certification-tracker/internal/platform/audit"
	"zenvosoft.com/organic-certification-tracker/internal/platform/store"
)

// Settings are the rules of the site. There is one record.
type Settings struct {
	store.Meta
	Organisation     string  `json:"organisation"`
	WarnDays         int64   `json:"warn_days"`         // warn this long before a certificate ends
	InspectionMonths int64   `json:"inspection_months"` // farms are inspected this often
	ManureN          float64 `json:"manure_n"`          // kg nitrogen per hectare and year from manure
	OrganicShare     float64 `json:"organic_share"`     // percent organic of the agricultural ingredients
	SecondPerson     bool    `json:"second_person"`
}

func defaults() Settings {
	return Settings{WarnDays: 60, InspectionMonths: 12, ManureN: 170, OrganicShare: 95, SecondPerson: true}
}

// Standard holds the conversion rules of one organic regulation.
type Standard struct {
	store.Meta
	Code            string `json:"code"`
	Name            string `json:"name"`
	AnnualMonths    int64  `json:"annual_months"`
	BeforeSowing    bool   `json:"before_sowing"` // annual crops: the time must be over at sowing, not only at harvest
	PerennialMonths int64  `json:"perennial_months"`
	InConversion    int64  `json:"in_conversion"` // months until "in conversion" may be claimed, 0 = never
	Basis           string `json:"basis"`         // where the rule was looked up
	Active          bool   `json:"active"`
}

// States of land, of a harvest and of a lot.
const (
	Organic      = "organic"
	Conversion   = "conversion"
	Conventional = "conventional"
)

// Claims lists the states, best first.
var Claims = [][2]string{{Organic, "Organic"}, {Conversion, "In conversion"}, {Conventional, "Not organic"}}

func rank(claim string) int {
	switch claim {
	case Organic:
		return 2
	case Conversion:
		return 1
	}
	return 0
}

// FieldState judges a crop on a field.
//
// start is the day on which the conversion began, or the day of the last
// prohibited substance if that is later. The land is organic from start plus
// the months of the standard. For annual crops some standards ask that this
// time is over at sowing, others only at harvest. For perennial crops the day
// of harvest counts.
func FieldState(st Standard, start Day, perennial bool, sown, harvest Day) string {
	if start == "" {
		return Conventional
	}
	ref, months := harvest, st.AnnualMonths
	if perennial {
		months = st.PerennialMonths
	} else if st.BeforeSowing {
		ref = sown
	}
	if ref != "" && ref >= start.AddMonths(int(months)) {
		return Organic
	}
	if st.InConversion > 0 && harvest >= start.AddMonths(int(st.InConversion)) {
		return Conversion
	}
	return Conventional
}

// OperatorKinds lists who can hold a certificate.
var OperatorKinds = [][2]string{{"own", "Our own company"}, {"farm", "Farm whose fields we keep"}, {"supplier", "Supplier or trader"}}

// Operator is a farm, a supplier or this company.
type Operator struct {
	store.Meta
	Code    string `json:"code"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Country string `json:"country"`
	Contact string `json:"contact"`
	NeedTC  bool   `json:"need_tc"` // every delivery needs a transaction or import certificate
	Active  bool   `json:"active"`
}

// Label names the operator.
func (o Operator) Label() string { return o.Code + " " + o.Name }

// Commodity is a crop or a product made from crops.
type Commodity struct {
	store.Meta
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Crop      bool    `json:"crop"`
	Perennial bool    `json:"perennial"`
	MaxYield  float64 `json:"max_yield"` // highest plausible kg per hectare and season, 0 = not checked
	Active    bool    `json:"active"`
}

// Label names the commodity.
func (c Commodity) Label() string { return c.Code + " " + c.Name }

// States of a certificate.
const (
	CertEntered   = "entered"
	CertVerified  = "verified"
	CertRefused   = "refused"
	CertWithdrawn = "withdrawn"
)

// Certificate is an organic certificate of an operator.
type Certificate struct {
	store.Meta
	OperatorID  int64  `json:"operator_id"`
	Number      string `json:"number"`
	Body        string `json:"body"` // control body with its code
	StandardID  int64  `json:"standard_id"`
	Issued      Day    `json:"issued"`
	Expires     Day    `json:"expires"`
	Status      string `json:"status"`
	EnteredBy   string `json:"entered_by"`
	VerifiedBy  string `json:"verified_by"`
	VerifiedHow string `json:"verified_how"`
	Withdrawn   Day    `json:"withdrawn"`
	Reason      string `json:"reason"`
}

// CertItem is a commodity named on a certificate, with the state it was
// certified in.
type CertItem struct {
	store.Meta
	CertificateID int64  `json:"certificate_id"`
	CommodityID   int64  `json:"commodity_id"`
	Claim         string `json:"claim"`
}

// Attachment is a scan of a certificate, kept in the data folder.
type Attachment struct {
	store.Meta
	CertificateID int64  `json:"certificate_id"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	Size          int    `json:"size"`
	Hash          string `json:"hash"`
	By            string `json:"by"`
}

// Field is a parcel of land.
type Field struct {
	store.Meta
	OperatorID int64   `json:"operator_id"`
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Area       float64 `json:"area"` // hectares
	StandardID int64   `json:"standard_id"`
	Start      Day     `json:"start"` // begin of conversion, empty = conventional
	Proof      string  `json:"proof"` // evidence for the begin
	Neighbours string  `json:"neighbours"`
	Buffer     float64 `json:"buffer"` // metres
	Active     bool    `json:"active"`
}

// Lists for inputs.
const (
	InputAllowed    = "allowed"
	InputRestricted = "restricted"
	InputProhibited = "prohibited"
)

// Choices for inputs and seed.
var (
	InputKinds  = [][2]string{{"manure", "Manure of animals"}, {"fertiliser", "Other fertiliser or soil improver"}, {"protection", "Plant protection"}, {"other", "Other"}}
	InputStates = [][2]string{{InputAllowed, "Allowed"}, {InputRestricted, "Only with permission"}, {InputProhibited, "Prohibited"}}
	SeedKinds   = [][2]string{{"organic", "Organic seed or plants"}, {"untreated", "Not organic, untreated, with permission"}, {"treated", "Treated or not allowed"}}
)

// Word returns the wording of a choice.
func Word(list [][2]string, key string) string {
	for _, x := range list {
		if x[0] == key {
			return x[1]
		}
	}
	return key
}

// Input is a substance that is brought onto fields.
type Input struct {
	store.Meta
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Status   string  `json:"status"`
	Basis    string  `json:"basis"`    // list or annex in which it was found
	Nitrogen float64 `json:"nitrogen"` // percent N of the weight
	Active   bool    `json:"active"`
}

// Label names the input.
func (i Input) Label() string { return i.Code + " " + i.Name }

// Application is one use of an input on a field.
type Application struct {
	store.Meta
	FieldID    int64   `json:"field_id"`
	InputID    int64   `json:"input_id"`
	Status     string  `json:"status"` // of the input on that day
	Day        Day     `json:"day"`
	Quantity   float64 `json:"quantity"` // kg or litres on the whole field
	NPerHa     float64 `json:"n_per_ha"`
	Reason     string  `json:"reason"`
	Permission string  `json:"permission"`
	Problem    string  `json:"problem"`
	By         string  `json:"by"`
}

// Planting is a crop on a field, from sowing to the end of the crop.
type Planting struct {
	store.Meta
	FieldID     int64   `json:"field_id"`
	CommodityID int64   `json:"commodity_id"`
	Area        float64 `json:"area"`
	Sown        Day     `json:"sown"`
	Seed        string  `json:"seed"`
	SeedRef     string  `json:"seed_ref"`
	Ended       Day     `json:"ended"`
	By          string  `json:"by"`
}

// Lot is a quantity with one origin. Kind says where it came from.
type Lot struct {
	store.Meta
	Code          string  `json:"code"`
	CommodityID   int64   `json:"commodity_id"`
	Kind          string  `json:"kind"` // bought, harvest or made
	OperatorID    int64   `json:"operator_id"`
	PlantingID    int64   `json:"planting_id"`
	CertificateID int64   `json:"certificate_id"`
	TC            string  `json:"tc"` // number of the transaction or import certificate
	Day           Day     `json:"day"`
	Quantity      float64 `json:"quantity"` // kg
	Claim         string  `json:"claim"`
	Blocked       bool    `json:"blocked"`
	Problem       string  `json:"problem"`
	By            string  `json:"by"`
	DecidedBy     string  `json:"decided_by"`
	Decision      string  `json:"decision"`
	Other         float64 `json:"other"` // kg of other agricultural ingredients, for made lots
	Share         float64 `json:"share"` // percent organic, for made lots
}

// Kinds of lots.
const (
	LotBought  = "bought"
	LotHarvest = "harvest"
	LotMade    = "made"
)

// LotKinds lists where lots come from.
var LotKinds = [][2]string{{LotBought, "Bought"}, {LotHarvest, "Own harvest"}, {LotMade, "Processed"}}

// Kinds of moves out of a lot.
const (
	MoveSale = "sale"
	MoveUse  = "use"
	MoveLoss = "loss"
)

// Move takes a quantity out of a lot.
type Move struct {
	store.Meta
	LotID    int64   `json:"lot_id"`
	Kind     string  `json:"kind"`
	Day      Day     `json:"day"`
	Quantity float64 `json:"quantity"`
	IntoLot  int64   `json:"into_lot"` // for uses
	Customer string  `json:"customer"`
	Document string  `json:"document"`
	Claim    string  `json:"claim"`  // on the delivery note
	Recall   string  `json:"recall"` // how the customer was told after a later problem
	Reason   string  `json:"reason"`
	By       string  `json:"by"`
}

// Results of an inspection.
var InspectionResults = [][2]string{{"ok", "No deviation"}, {"minor", "Minor deviation"}, {"major", "Major deviation"}}

// InspectionKinds lists who inspected.
var InspectionKinds = [][2]string{{"internal", "Internal inspection"}, {"body", "Yearly inspection by the control body"}, {"surprise", "Unannounced inspection by the control body"}}

// Inspection is a finished inspection of a farm.
type Inspection struct {
	store.Meta
	OperatorID int64  `json:"operator_id"`
	Kind       string `json:"kind"`
	Day        Day    `json:"day"`
	Inspector  string `json:"inspector"`
	Result     string `json:"result"`
	Text       string `json:"text"`
	Due        Day    `json:"due"` // for the correction
	Fix        string `json:"fix"`
	FixBy      string `json:"fix_by"`
	ClosedBy   string `json:"closed_by"`
	Check      string `json:"check"`
}

// Open reports whether a deviation still needs work.
func (i Inspection) Open() bool { return i.Result != "ok" && i.ClosedBy == "" }

// Service is the entry point to all operations.
type Service struct {
	db           *store.DB
	log          *audit.Log
	files        string
	settings     *store.Table[Settings, *Settings]
	standards    *store.Table[Standard, *Standard]
	operators    *store.Table[Operator, *Operator]
	commodities  *store.Table[Commodity, *Commodity]
	certificates *store.Table[Certificate, *Certificate]
	certItems    *store.Table[CertItem, *CertItem]
	attachments  *store.Table[Attachment, *Attachment]
	fields       *store.Table[Field, *Field]
	inputs       *store.Table[Input, *Input]
	applications *store.Table[Application, *Application]
	plantings    *store.Table[Planting, *Planting]
	lots         *store.Table[Lot, *Lot]
	moves        *store.Table[Move, *Move]
	inspections  *store.Table[Inspection, *Inspection]
}

// New registers the tables. files is the folder for scanned certificates.
func New(db *store.DB, log *audit.Log, files string) *Service {
	return &Service{db: db, log: log, files: files,
		settings:     store.NewTable[Settings](db, "settings"),
		standards:    store.NewTable[Standard](db, "standards"),
		operators:    store.NewTable[Operator](db, "operators"),
		commodities:  store.NewTable[Commodity](db, "commodities"),
		certificates: store.NewTable[Certificate](db, "certificates"),
		certItems:    store.NewTable[CertItem](db, "certificate_items"),
		attachments:  store.NewTable[Attachment](db, "attachments"),
		fields:       store.NewTable[Field](db, "fields"),
		inputs:       store.NewTable[Input](db, "inputs"),
		applications: store.NewTable[Application](db, "applications"),
		plantings:    store.NewTable[Planting](db, "plantings"),
		lots:         store.NewTable[Lot](db, "lots"),
		moves:        store.NewTable[Move](db, "moves"),
		inspections:  store.NewTable[Inspection](db, "inspections"),
	}
}

func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

// Has reports whether text contains search, ignoring case.
func Has(text, search string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(strings.TrimSpace(search)))
}
