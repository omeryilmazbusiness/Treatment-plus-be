package domain_test

import (
	"strings"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/subscription/domain"
)

func TestNormalizeLocale(t *testing.T) {
	cases := map[string]string{
		"ru":                       "ru",
		"RU":                       "ru",
		"ru-RU,ru;q=0.9,en;q=0.8":  "ru",
		"en-US,en;q=0.9":           "en",
		"ar-SA":                    "ar",
		"tr-TR":                    "tr",
		"fr-FR,de;q=0.8":           "",
		"":                         "",
	}
	for in, want := range cases {
		if got := domain.NormalizeLocale(in); got != want {
			t.Errorf("NormalizeLocale(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLocalizePlan_AllSupportedLocales(t *testing.T) {
	base := domain.SubscriptionPlan{
		ID:          "ultimate_yearly",
		Name:        "Professional (Yearly)",
		Description: "Kurumsal PDF, 3D simülasyon ve interaktif web sunumu. Aylık 60 kredi.",
		PlanQuota:   60,
		Features:    []string{"Everything in Professional Monthly"},
	}

	ru := domain.LocalizePlan(base, "ru")
	if !strings.Contains(ru.Description, "60 кредитов") {
		t.Fatalf("expected Russian description with quota 60, got %q", ru.Description)
	}
	if len(ru.Features) == 0 || !strings.Contains(ru.Features[0], "Professional") || strings.Contains(ru.Features[0], "Everything") {
		t.Fatalf("expected Russian features, got %#v", ru.Features)
	}

	tr := domain.LocalizePlan(base, "tr")
	if !strings.Contains(tr.Features[1], "Ücretsiz") {
		t.Fatalf("expected Turkish features, got %#v", tr.Features)
	}

	ar := domain.LocalizePlan(base, "ar")
	if !strings.Contains(ar.Description, "60") || !strings.Contains(ar.Description, "شهرياً") {
		t.Fatalf("expected Arabic description, got %q", ar.Description)
	}

	en := domain.LocalizePlan(base, "en")
	if !strings.Contains(en.Description, "60 credits per month") {
		t.Fatalf("expected English description, got %q", en.Description)
	}
}

func TestLocalizeAddonPack(t *testing.T) {
	pack := domain.CreditAddonPack{
		ID:          "addon_30",
		Label:       "+30 Ek Kredi",
		Description: "Aylık artışlar için en çok tercih edilen ek kredi paketi.",
		Credits:     30,
	}

	ru := domain.LocalizeAddonPack(pack, "ru")
	if ru.Label != "+30 доп. кредитов" {
		t.Fatalf("unexpected Russian label: %q", ru.Label)
	}
	if !strings.Contains(ru.Description, "пакет") {
		t.Fatalf("unexpected Russian description: %q", ru.Description)
	}
}
