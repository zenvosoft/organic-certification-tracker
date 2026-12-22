package domain

import (
	"path/filepath"
	"strings"
	"testing"

	"zenvosoft.com/organic-certification-tracker/internal/platform/audit"
	"zenvosoft.com/organic-certification-tracker/internal/platform/store"
)

func TestFieldState(t *testing.T) {
	eu := Standard{AnnualMonths: 24, BeforeSowing: true, PerennialMonths: 36, InConversion: 12}
	us := Standard{AnnualMonths: 36, PerennialMonths: 36}
	for _, x := range []struct {
		name          string
		st            Standard
		start         Day
		perennial     bool
		sown, harvest Day
		want          string
	}{
		{"no conversion", eu, "", false, "2026-01-01", "2026-08-01", Conventional},
		{"sown on the first day after conversion", eu, "2024-03-01", false, "2026-03-01", "2026-08-01", Organic},
		{"sown one day too early", eu, "2024-03-01", false, "2026-02-28", "2026-08-01", Conversion},
		{"harvest after 12 months", eu, "2025-08-01", false, "2026-03-01", "2026-08-01", Conversion},
		{"harvest one day before 12 months", eu, "2025-08-02", false, "2026-03-01", "2026-08-01", Conventional},
		{"fruit trees after 36 months", eu, "2023-08-01", true, "2010-01-01", "2026-08-01", Organic},
		{"fruit trees one day before", eu, "2023-08-02", true, "2010-01-01", "2026-08-01", Conversion},
		{"harvest counts, not sowing", us, "2023-08-01", false, "2026-03-01", "2026-08-01", Organic},
		{"no claim in conversion", us, "2023-08-02", false, "2026-03-01", "2026-08-01", Conventional},
	} {
		if got := FieldState(x.st, x.start, x.perennial, x.sown, x.harvest); got != x.want {
			t.Errorf("%s: %s, want %s", x.name, got, x.want)
		}
	}
}

func TestCertProblem(t *testing.T) {
	c := Certificate{Number: "A", Status: CertVerified, Issued: "2026-01-01", Expires: "2026-12-31"}
	for day, ok := range map[Day]bool{"2025-12-31": false, "2026-01-01": true, "2026-12-31": true, "2027-01-01": false} {
		if (CertProblem(c, day) == "") != ok {
			t.Errorf("%s: %q", string(day), CertProblem(c, day))
		}
	}
	c.Status, c.Withdrawn = CertWithdrawn, "2026-06-01"
	if CertProblem(c, "2026-05-31") != "" || CertProblem(c, "2026-06-01") == "" {
		t.Error("a withdrawn certificate counts until the day before")
	}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// TestChain follows wheat from the field to a sale and then finds a
// prohibited spray that was used before the harvest.
func TestChain(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(db, audit.New(db), filepath.Join(dir, "files"))
	if err := db.Load(); err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id := must[int64](t)
	today := Today()
	ok(s.LoadStandards("a"))
	wheat := id(s.SaveCommodity("a", Commodity{Code: "W", Name: "Wheat", Crop: true, MaxYield: 5000, Active: true}))
	flour := id(s.SaveCommodity("a", Commodity{Code: "F", Name: "Flour", Active: true}))
	own := id(s.SaveOperator("a", Operator{Code: "O", Name: "Mill", Kind: "own", Active: true}))
	farm := id(s.SaveOperator("a", Operator{Code: "B", Name: "Farm", Kind: "farm", Active: true}))
	for holder, product := range map[int64]int64{own: flour, farm: wheat} {
		c := id(s.AddCertificate("a", Certificate{OperatorID: holder, Number: "C", Body: "X", StandardID: 1, Issued: today.Add(-300), Expires: today.Add(60)}))
		ok(s.SetCertItem("a", c, product, Organic))
		if s.VerifyCertificate("a", c, true, "x") == nil {
			t.Error("the same person verified")
		}
		ok(s.VerifyCertificate("b", c, true, "register"))
	}
	field := id(s.SaveField("a", Field{OperatorID: farm, Code: "1", Area: 2, StandardID: 1, Start: today.Add(-1200), Proof: "x", Active: true}))
	_ = id(s.Plant("a", Planting{FieldID: field, CommodityID: wheat, Area: 2, Sown: today.Add(-200), Seed: "organic"}))
	lot := must[Lot](t)
	raw := lot(s.Harvest("a", 1, Lot{Code: "W1", Day: today.Add(-20), Quantity: 8000}))
	if raw.Claim != Organic || raw.Blocked {
		t.Fatalf("harvest: %+v", raw)
	}
	if x := lot(s.Harvest("a", 1, Lot{Code: "W2", Day: today.Add(-19), Quantity: 2001})); !x.Blocked || !strings.Contains(x.Problem, "plausible") {
		t.Errorf("yield: %+v", x)
	}
	made := lot(s.Make("a", Lot{CommodityID: flour, Code: "F1", Day: today.Add(-10), Quantity: 780, Other: 50}, []Part{{raw.ID, 950}}))
	if made.Claim != Organic || made.Share != 95 {
		t.Errorf("share: %+v", made)
	}
	if x := lot(s.Make("a", Lot{CommodityID: flour, Code: "F2", Day: today.Add(-10), Quantity: 700, Other: 51}, []Part{{raw.ID, 949}})); x.Claim != Conventional {
		t.Errorf("share below the limit: %+v", x)
	}
	ok(s.Sell("a", Move{LotID: made.ID, Day: today, Quantity: 100, Customer: "K", Document: "1", Claim: Organic}))
	if s.Sell("a", Move{LotID: made.ID, Day: today, Quantity: 681, Customer: "K", Document: "2", Claim: Organic}) == nil {
		t.Error("sold more than was left")
	}
	_ = id(s.SaveInput("a", Input{Code: "G", Name: "Spray", Kind: "protection", Status: InputProhibited, Basis: "x", Active: true}))
	n, _, err := s.Apply("a", Application{FieldID: field, InputID: 1, Day: today.Add(-30), Quantity: 5, Reason: "drift"})
	ok(err)
	if n != 2 { // W1 and F1; W2 was blocked before, F2 has no claim
		t.Errorf("blocked %d lots", n)
	}
	b, err := s.Board()
	ok(err)
	if len(b.Tell) != 1 || b.Tell[0].Move.Document != "1" {
		t.Errorf("to inform: %+v", b.Tell)
	}
	if err := s.Decide("b", raw.ID, true, "x"); err == nil {
		t.Error("released against the field record")
	}
	ok(s.Decide("b", raw.ID, false, "Spray before harvest"))
	rows, err := s.Balance(today.Add(-100), today)
	ok(err)
	for _, r := range rows {
		if r.Commodity.ID == flour && (r.Claim != Conventional || r.SoldLower != 100 || r.Closing != 780+700-100) {
			t.Errorf("balance: %+v", r)
		}
	}
}
