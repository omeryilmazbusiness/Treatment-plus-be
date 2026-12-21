package domain_test

import (
	"strings"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/plan/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/money"
)

func TestClassicFormSectionsOrder(t *testing.T) {
	sections := domain.ClassicFormSections()
	if len(sections) != 5 {
		t.Fatalf("len %d", len(sections))
	}
	want := []string{"presentation", "patient", "situation", "visits", "discounts"}
	for i, id := range want {
		if sections[i].ID != id || sections[i].Order != i+1 {
			t.Fatalf("section %d = %+v", i, sections[i])
		}
	}
	if sections[0].Fields[0].Name != "palette" || sections[0].Fields[1].Name != "locale" {
		t.Fatalf("presentation fields %+v", sections[0].Fields)
	}
	for _, s := range sections {
		for _, f := range s.Fields {
			if strings.HasPrefix(f.Name, "clinic.") || f.Name == "logo_key" {
				t.Fatalf("clinic brand leaked into plan form: %s", f.Name)
			}
			if f.Name == "situation.tooth_findings.status" && len(f.Enum) != 8 {
				t.Fatalf("expected 8 tooth finding statuses, got %v", f.Enum)
			}
			if f.Name == "items.animation_code" && len(f.Enum) != 32 {
				t.Fatalf("expected 32 animation codes in form enum, got %d", len(f.Enum))
			}
		}
	}
}

func TestCalculateTotals_PackageDoesNotAdd(t *testing.T) {
	items := []domain.Item{
		{
			Quantity:  2,
			UnitPrice: 100000, // 1000.00 TL in kuruş
			IsPackage: false,
		},
		{
			Quantity:  1,
			UnitPrice: 500000, // 5000.00 TL
			IsPackage: true,   // Package item -> should add 0
		},
	}
	discounts := []domain.Discount{
		{
			Label:  "Nakit İndirimi",
			Amount: 20000, // 200.00 TL
		},
	}

	totals, err := domain.CalculateTotals(items, discounts, money.TRY)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Subtotal: 2 * 100000 = 200000 (package ignored)
	if totals.Subtotal != 200000 {
		t.Errorf("expected subtotal 200000, got %d", totals.Subtotal)
	}
	// Discount: 20000
	if totals.Discount != 20000 {
		t.Errorf("expected discount 20000, got %d", totals.Discount)
	}
	// Grand: 200000 - 20000 = 180000
	if totals.Grand != 180000 {
		t.Errorf("expected grand 180000, got %d", totals.Grand)
	}
}

func TestCalculateTotals_DiscountExceedsSubtotal(t *testing.T) {
	items := []domain.Item{
		{Quantity: 1, UnitPrice: 50000, IsPackage: false},
	}
	discounts := []domain.Discount{
		{Amount: 100000},
	}
	totals, err := domain.CalculateTotals(items, discounts, money.TRY)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if totals.Grand != 0 {
		t.Errorf("expected grand total not to go below 0, got %d", totals.Grand)
	}
	if totals.Discount != totals.Subtotal {
		t.Errorf("discount %d must be capped at subtotal %d", totals.Discount, totals.Subtotal)
	}
}

func TestItem_LineTotal(t *testing.T) {
	it := domain.Item{Quantity: 3, UnitPrice: 15000, IsPackage: false}
	if it.LineTotal() != 45000 {
		t.Errorf("expected 45000, got %d", it.LineTotal())
	}
	itPkg := domain.Item{Quantity: 3, UnitPrice: 15000, IsPackage: true}
	if itPkg.LineTotal() != 0 {
		t.Errorf("expected 0 for package item, got %d", itPkg.LineTotal())
	}
}

func TestItemTeethAndSituation(t *testing.T) {
	first, all := domain.ItemTeeth(nil, []string{"16", "16", "17"})
	if first == nil || *first != "16" || len(all) != 2 {
		t.Fatalf("%v %v", first, all)
	}
	sit := domain.MergeSituation([]string{"Gingivitis"}, domain.Situation{
		ToothFindings: []domain.ToothFinding{{Tooth: "16", Status: "missing"}},
	})
	if sit.Diagnoses()[0] != "Gingivitis" || sit.ToothFindings[0].Status != domain.ToothMissing {
		t.Fatalf("%+v", sit)
	}
}

func TestPatient_Validate(t *testing.T) {
	p := domain.Patient{ID: id.New(), Name: "Ahmet Yılmaz"}
	if err := p.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	pEmpty := domain.Patient{ID: id.New(), Name: "   "}
	if err := pEmpty.Validate(); err == nil {
		t.Fatalf("expected error for empty name")
	}
}

func TestPlan_CanModifyAndIsReadyOrPresented(t *testing.T) {
	draft := domain.Plan{Status: domain.StatusDraft}
	if !draft.CanModify() {
		t.Errorf("draft plan should be modifiable")
	}
	if draft.IsReadyOrPresented() {
		t.Errorf("draft plan should not be ready or presented")
	}

	ready := domain.Plan{Status: domain.StatusReady}
	if ready.CanModify() {
		t.Errorf("ready plan should not be modifiable")
	}
	if !ready.IsReadyOrPresented() {
		t.Errorf("ready plan should be considered ready or presented")
	}

	sent := domain.Plan{Status: domain.StatusSent}
	if sent.CanModify() || !sent.IsReadyOrPresented() {
		t.Errorf("sent plan should be locked and ready")
	}

	viewed := domain.Plan{Status: domain.StatusViewed}
	if viewed.CanModify() || !viewed.IsReadyOrPresented() {
		t.Errorf("viewed plan should be locked and ready")
	}

	accepted := domain.Plan{Status: domain.StatusAccepted}
	if accepted.CanModify() || !accepted.IsReadyOrPresented() {
		t.Errorf("accepted plan should be locked and ready")
	}

	expired := domain.Plan{Status: domain.StatusExpired}
	if expired.CanModify() {
		t.Errorf("expired plan should not be modifiable")
	}
	if expired.IsReadyOrPresented() {
		t.Errorf("expired plan should not be considered active ready")
	}
}

func TestPlan_Validate(t *testing.T) {
	wsID := id.New()
	patID := id.New()

	valid := domain.Plan{
		WorkspaceID: wsID,
		PatientID:   patID,
		Title:       "Valid Title",
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid plan, got %v", err)
	}

	noWs := domain.Plan{
		PatientID: patID,
		Title:     "Title",
	}
	if err := noWs.Validate(); err == nil {
		t.Errorf("expected error for zero workspace ID")
	}

	noPat := domain.Plan{
		WorkspaceID: wsID,
		Title:       "Title",
	}
	if err := noPat.Validate(); err == nil {
		t.Errorf("expected error for zero patient ID")
	}

	noTitle := domain.Plan{
		WorkspaceID: wsID,
		PatientID:   patID,
		Title:       "   ",
	}
	if err := noTitle.Validate(); err == nil {
		t.Errorf("expected error for empty title")
	}
}
