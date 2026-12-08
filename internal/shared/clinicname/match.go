// Package clinicname provides normalization and conflict matching for clinic names.
// It is shared between identity (registration / Google auth) and clinic (settings updates)
// so both bounded contexts enforce identical uniqueness rules.
package clinicname

import (
	"strings"
	"unicode"
)

// genericTokens are common clinic/dental/title words stripped when extracting the
// core brand of a clinic name (e.g. "Ali Klinik" -> "ali", "Dr. Ali Dental Clinic" -> "ali").
var genericTokens = map[string]struct{}{
	"klinik":      {},
	"klinigi":     {},
	"klinikleri":  {},
	"clinic":      {},
	"clinics":     {},
	"poliklinik":  {},
	"poliklinigi": {},
	"dis":         {},
	"dental":      {},
	"dent":        {},
	"dentist":     {},
	"dentistry":   {},
	"agiz":        {},
	"saglik":      {},
	"sagligi":     {},
	"merkez":      {},
	"merkezi":     {},
	"center":      {},
	"centre":      {},
	"hastane":     {},
	"hastanesi":   {},
	"hospital":    {},
	"estetik":     {},
	"aesthetic":   {},
	"aesthetics":  {},
	"hekimligi":   {},
	"dr":          {},
	"dt":          {},
	"prof":        {},
	"uzm":         {},
	"ve":          {},
	"and":         {},
	"the":         {},
}

// attachedAffixes are generic clinic/dental words stripped from the start or end
// of a spaceless name (e.g. "AliKlinik" -> "ali", "KlinikAli" -> "ali").
// Ordered longest-first so compound words are stripped before shorter roots.
var attachedAffixes = []string{
	"poliklinigi",
	"poliklinik",
	"klinikleri",
	"klinigi",
	"klinik",
	"clinics",
	"clinic",
	"dentistry",
	"dentist",
	"dental",
	"merkezi",
	"merkez",
	"dis",
}

type parsed struct {
	compact    string
	core       string
	coreTokens []string
	allGeneric bool
}

// Matches reports whether two clinic names conflict in any normalized form:
//   - case-insensitive and Turkish/diacritic-folded ("ALİ" == "ali", "İSTANBUL" == "istanbul")
//   - punctuation and whitespace insensitive ("A.L.İ." == "Ali", "Dent-Spa" == "Dent Spa")
//   - generic clinic/dental suffix/prefix insensitive ("Ali Klinik" == "Ali" == "AliKlinik" == "Ali Diş Kliniği")
//   - core-brand containment for brands of length >= 3 ("Ali Klinik" conflicts with "Ali Smile" or "Ali 2")
func Matches(candidate, existing string) bool {
	if IsPlaceholder(existing) {
		return false
	}
	a := parse(candidate)
	b := parse(existing)
	if a.compact == "" || b.compact == "" {
		return false
	}

	// 1. Exact normalized match (handles all-generic names like "Dental Clinic" == "dental-clinic").
	if a.compact == b.compact {
		return true
	}

	// Do not let an all-generic name (e.g. "Dental Clinic") block a distinct named clinic.
	if a.allGeneric || b.allGeneric {
		return false
	}

	// 2. Exact core brand match (e.g. "Ali Klinik" vs "Ali", "AliKlinik" vs "A.L.İ.").
	if a.core != "" && a.core == b.core {
		return true
	}

	// 3. Containment on core brand when the shorter core is at least 3 characters.
	if len(a.core) >= 3 && strings.Contains(b.core, a.core) {
		return true
	}
	if len(b.core) >= 3 && strings.Contains(a.core, b.core) {
		return true
	}

	// 4. Whole-token match for 2-character core brands (e.g. "AB Klinik" vs "AB 2").
	if len(a.core) == 2 && containsToken(b.coreTokens, a.core) {
		return true
	}
	if len(b.core) == 2 && containsToken(a.coreTokens, b.core) {
		return true
	}

	return false
}

func parse(raw string) parsed {
	tokens := tokenize(raw)
	if len(tokens) == 0 {
		return parsed{}
	}
	compact := strings.Join(tokens, "")

	var coreTokens []string
	for _, tok := range tokens {
		if _, isGeneric := genericTokens[tok]; !isGeneric {
			coreTokens = append(coreTokens, tok)
		}
	}

	if len(coreTokens) == 0 {
		return parsed{
			compact:    compact,
			core:       compact,
			allGeneric: true,
		}
	}

	core := stripAttachedAffixes(strings.Join(coreTokens, ""))
	if core == "" {
		return parsed{
			compact:    compact,
			core:       compact,
			allGeneric: true,
		}
	}

	return parsed{
		compact:    compact,
		core:       core,
		coreTokens: coreTokens,
	}
}

func stripAttachedAffixes(s string) string {
	changed := true
	for changed {
		changed = false
		for _, affix := range attachedAffixes {
			if strings.HasSuffix(s, affix) && len(s)-len(affix) >= 2 {
				s = s[:len(s)-len(affix)]
				changed = true
				break
			}
			if strings.HasPrefix(s, affix) && len(s)-len(affix) >= 2 {
				s = s[len(affix):]
				changed = true
				break
			}
		}
	}
	return s
}

func tokenize(raw string) []string {
	var tokens []string
	var cur strings.Builder

	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}

	for _, r := range raw {
		folded, ok := foldRune(r)
		if !ok {
			flush()
			continue
		}
		cur.WriteRune(folded)
	}
	flush()
	return tokens
}

// foldRune folds Turkish and common Latin accented characters to lowercase ASCII
// letters/digits, returning ok=false for whitespace, punctuation, and symbols.
func foldRune(r rune) (rune, bool) {
	switch r {
	case 'İ', 'I', 'ı', 'i', 'î', 'Î', 'ï', 'Ï', 'í', 'Í', 'ì', 'Ì':
		return 'i', true
	case 'Ş', 'ş':
		return 's', true
	case 'Ğ', 'ğ':
		return 'g', true
	case 'Ü', 'ü', 'û', 'Û', 'ú', 'Ú', 'ù', 'Ù':
		return 'u', true
	case 'Ö', 'ö', 'ô', 'Ô', 'ó', 'Ó', 'ò', 'Ò', 'õ', 'Õ':
		return 'o', true
	case 'Ç', 'ç':
		return 'c', true
	case 'Â', 'â', 'Á', 'á', 'À', 'à', 'Ä', 'ä', 'Ã', 'ã':
		return 'a', true
	case 'É', 'é', 'È', 'è', 'Ê', 'ê', 'Ë', 'ë':
		return 'e', true
	case 'Ñ', 'ñ':
		return 'n', true
	}

	r = unicode.ToLower(r)
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return r, true
	}
	return 0, false
}

// IsPlaceholder reports whether name is the system-generated fallback workspace name
// (used when a Google profile has no usable/unique display name) and should not
// block real clinic names.
func IsPlaceholder(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "Clinic Workspace")
}

func containsToken(tokens []string, target string) bool {
	for _, t := range tokens {
		if t == target {
			return true
		}
	}
	return false
}
