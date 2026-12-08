package clinicname_test

import (
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/clinicname"
)

func TestMatches(t *testing.T) {
	cases := []struct {
		name      string
		candidate string
		existing  string
		want      bool
	}{
		// User's exact example: "Ali Klinik" vs all variations of "Ali"
		{"exact", "Ali Klinik", "Ali Klinik", true},
		{"without klinik suffix", "Ali", "Ali Klinik", true},
		{"uppercase turkish", "ALİ", "Ali Klinik", true},
		{"uppercase turkish with klinik", "ALİ KLİNİK", "Ali Klinik", true},
		{"dotted spelling", "A.L.İ.", "Ali Klinik", true},
		{"spaced letters", "A L I", "Ali Klinik", true},
		{"no space attached", "AliKlinik", "Ali Klinik", true},
		{"attached prefix", "KlinikAli", "Ali Klinik", true},
		{"dental suffix", "Ali Dental", "Ali Klinik", true},
		{"turkish dis klinigi", "Ali Diş Kliniği", "Ali Klinik", true},
		{"doctor title", "Dr. Ali", "Ali Klinik", true},
		{"numbered variant", "Ali 2", "Ali Klinik", true},
		{"brand extension", "Ali Smile", "Ali Klinik", true},
		{"hyphenated", "ali-klinik", "Ali Klinik", true},
		{"reverse order", "Ali Klinik", "Ali", true},

		// Turkish character folding
		{"turkish folding full", "İstanbul Diş Kliniği", "ISTANBUL DIS KLINIGI", true},
		{"turkish special chars", "Çağdaş Şifa Kliniği", "cagdas sifa", true},
		{"turkish o u g", "Güneş Özgür Klinik", "gunes ozgur dental", true},

		// Distinct clinics must NOT conflict
		{"different names", "Veli Klinik", "Ali Klinik", false},
		{"different brands", "DentSpa", "Ali Klinik", false},
		{"single char brand no substring", "Same Mail", "Klinik A", false},
		{"single char brand distinct", "Klinik B", "Klinik A", false},
		{"single char brand same", "A", "Klinik A", true},

		// All-generic names
		{"all generic exact", "Dental Clinic", "dental-clinic", true},
		{"all generic does not block named", "Ali Dental Clinic", "Dental Clinic", false},
		{"named does not match all generic", "Dental Clinic", "Ali Dental Clinic", false},

		// Placeholder must not block real clinics
		{"placeholder ignored", "My Workspace", "Clinic Workspace", false},
		{"placeholder ignored exact", "Clinic Workspace", "Clinic Workspace", false},

		// Empty inputs
		{"empty candidate", "", "Ali Klinik", false},
		{"empty existing", "Ali Klinik", "", false},
		{"punctuation only", "---", "Ali Klinik", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := clinicname.Matches(tc.candidate, tc.existing)
			if got != tc.want {
				t.Errorf("Matches(%q, %q) = %v, want %v", tc.candidate, tc.existing, got, tc.want)
			}
		})
	}
}
