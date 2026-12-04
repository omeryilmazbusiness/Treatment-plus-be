package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/identity/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
)

func TestCurrentTermsDeterministicAndComplete(t *testing.T) {
	tr1 := domain.CurrentTerms("tr")
	tr2 := domain.CurrentTerms("TR")
	fallback := domain.CurrentTerms("de")

	if tr1.Locale != "tr" || tr2.Locale != "tr" || fallback.Locale != "tr" {
		t.Fatalf("expected tr locale, got %q %q %q", tr1.Locale, tr2.Locale, fallback.Locale)
	}
	if tr1.SHA256 != tr2.SHA256 || len(tr1.SHA256) != 64 {
		t.Fatalf("expected deterministic 64-char sha256, got %q vs %q", tr1.SHA256, tr2.SHA256)
	}
	if tr1.Version != domain.CurrentTermsVersion {
		t.Fatalf("version mismatch: %s", tr1.Version)
	}

	en := domain.CurrentTerms("en")
	if en.Locale != "en" || len(en.SHA256) != 64 || en.SHA256 == tr1.SHA256 {
		t.Fatalf("unexpected en terms: locale=%s sha=%s", en.Locale, en.SHA256)
	}
	ar := domain.CurrentTerms("ar")
	if ar.Locale != "ar" || len(ar.SHA256) != 64 || ar.SHA256 == tr1.SHA256 || len(ar.Sections) != 5 {
		t.Fatalf("unexpected ar terms: locale=%s sha=%s sections=%d", ar.Locale, ar.SHA256, len(ar.Sections))
	}
	ru := domain.CurrentTerms("ru")
	if ru.Locale != "ru" || len(ru.SHA256) != 64 || ru.SHA256 == tr1.SHA256 || len(ru.Sections) != 5 {
		t.Fatalf("unexpected ru terms: locale=%s sha=%s sections=%d", ru.Locale, ru.SHA256, len(ru.Sections))
	}

	var hasIPClause, hasLegalRemedies bool
	for _, s := range tr1.Sections {
		if s.ID == "intellectual_property_anti_theft" && strings.TrimSpace(s.Body) != "" {
			hasIPClause = true
		}
		if s.ID == "legal_remedies" && strings.Contains(strings.ToLower(s.Body), "hukuki") {
			hasLegalRemedies = true
		}
	}
	if !hasIPClause || !hasLegalRemedies {
		t.Fatalf("missing required clauses: ip=%v legal=%v", hasIPClause, hasLegalRemedies)
	}
}

func TestValidateTermsAcceptance(t *testing.T) {
	if _, err := domain.ValidateTermsAcceptance(false, domain.CurrentTermsVersion, "tr"); !errors.Is(err, errx.ErrInvalid) {
		t.Fatalf("expected ErrInvalid when not accepted, got %v", err)
	}
	if _, err := domain.ValidateTermsAcceptance(true, "", "tr"); !errors.Is(err, errx.ErrInvalid) {
		t.Fatalf("expected ErrInvalid when version empty, got %v", err)
	}
	if _, err := domain.ValidateTermsAcceptance(true, "0.9.0", "tr"); !errors.Is(err, errx.ErrInvalid) {
		t.Fatalf("expected ErrInvalid when version outdated, got %v", err)
	}
	doc, err := domain.ValidateTermsAcceptance(true, domain.CurrentTermsVersion, "en")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if doc.Locale != "en" || doc.Version != domain.CurrentTermsVersion || len(doc.SHA256) != 64 {
		t.Fatalf("unexpected doc: %+v", doc)
	}
}
