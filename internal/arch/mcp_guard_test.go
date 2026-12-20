package arch_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The MCP connector must never be able to raise or buy credits, change tiers or touch billing.
// These guards fail the build if anyone wires such a capability into it.

var creditRaisers = []string{
	"Subscribe", "ChangeTier", "PurchaseCreditAddon", "CancelSubscription", "ProvisionNewClinic",
	"AddBonusPlanQuota", "ResetUsage", "RecordPDFUsage", "RecordWebPresentationUsage", "GrantCredit", "AddCredit",
	"ListAddons", "BonusPlanQuota",
}

func goFiles(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func TestMCPPackagesHaveNoCreditRaisingSymbols(t *testing.T) {
	for _, f := range goFiles(t, filepath.Join("..", "mcp")) {
		b, _ := os.ReadFile(f)
		src := string(b)
		for _, bad := range creditRaisers {
			if regexp.MustCompile(`\b` + bad + `\b`).MatchString(src) {
				t.Errorf("%s references %s", f, bad)
			}
		}
		// the connector may only know subscription data through its own read-only port
		if strings.Contains(src, "internal/subscription") {
			t.Errorf("%s imports the subscription context directly", f)
		}
	}
}

// bootstrap/mcp.go is the only place connecting the connector to real services. Whitelist the calls.
func TestMCPBootstrapOnlyCallsAllowlistedServiceMethods(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "bootstrap", "mcp.go"))
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{
		// subscription: read-only status + the draft allowance check (no mutation)
		"sub.CanCreateDraft": true, "svc.GetCurrentSubscription": true,
		// plan
		"svc.CreateClassic": true, "svc.GetPlan": true, "svc.ListPlans": true, "svc.SetReady": true,
		// catalog
		"svc.ListTreatments": true, "svc.GetTreatmentPrice": true,
		// share
		"svc.CreateShareLink": true,
		// identity lookups
		"lookup.FindByEmail": true, "lookup.FindByUserAndWorkspace": true, "lookup.IsUserDisabled": true,
		"hasher.Hash": true, "hasher.Verify": true, "a.settings.GetClinicSettings": true,
	}
	re := regexp.MustCompile(`\b(a\.settings|a\.lookup|a\.hasher|a\.sub|a\.svc|lookup|hasher)\.([A-Z]\w*)\(`)
	for _, m := range re.FindAllStringSubmatch(string(b), -1) {
		recv := strings.TrimPrefix(m[1], "a.")
		key := recv + "." + m[2]
		if recv == "settings" {
			key = "a.settings." + m[2]
		}
		if !allowed[key] {
			t.Errorf("bootstrap/mcp.go calls %s, which is not on the connector allowlist", key)
		}
	}
	for _, bad := range creditRaisers {
		if regexp.MustCompile(`\b` + bad + `\b`).Match(b) {
			t.Errorf("bootstrap/mcp.go references %s", bad)
		}
	}
}
