package domain

import (
	"encoding/json"
	"strings"
)

const (
	ToothIntact    = "intact"
	ToothMissing   = "missing"
	ToothFilled    = "filled"
	ToothCrown     = "crown"
	ToothCaries    = "caries"
	ToothRootCanal = "root_canal"
	ToothImplant   = "implant"
	ToothBridge    = "bridge"
)

// ToothFinding is one FDI cell on the current-situation odontogram (Wise p.9).
type ToothFinding struct {
	Tooth  string `json:"tooth"`
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

func (f ToothFinding) Normalize() ToothFinding {
	return ToothFinding{
		Tooth:  strings.TrimSpace(f.Tooth),
		Status: strings.ToLower(strings.TrimSpace(f.Status)),
		Note:   strings.TrimSpace(f.Note),
	}
}

func (f ToothFinding) Valid() bool {
	if f.Tooth == "" {
		return false
	}
	switch f.Status {
	case "", ToothIntact, ToothMissing, ToothFilled, ToothCrown, ToothCaries, ToothRootCanal, ToothImplant, ToothBridge:
		return true
	default:
		return false
	}
}

// Situation is the per-PDF current state: panoramic x-ray + odontogram + general notes (Wise p.8–9).
type Situation struct {
	XrayKey          string                 `json:"xray_key,omitempty"`
	ChartTeeth       []string               `json:"chart_teeth,omitempty"`
	ToothFindings    []ToothFinding         `json:"tooth_findings,omitempty"`
	GeneralDiagnoses []string               `json:"general_diagnoses,omitempty"`
	Doctor           *ClinicDoctorSnapshot  `json:"doctor,omitempty"`
	Doctors          []ClinicDoctorSnapshot `json:"doctors,omitempty"`
	TemplateID       string                 `json:"template_id,omitempty"`
}

func (s *Situation) UnmarshalJSON(data []byte) error {
	type rawDoctor struct {
		Name          string               `json:"name"`
		Title         string               `json:"title"`
		Subtitle      string               `json:"subtitle"`
		Bio           string               `json:"bio"`
		PhotoKey      string               `json:"photo_key"`
		PhotoKeyCamel string               `json:"photoKey"`
		Stats         []ClinicStatSnapshot `json:"stats,omitempty"`
	}
	toSnap := func(d rawDoctor) ClinicDoctorSnapshot {
		pk := d.PhotoKey
		if pk == "" {
			pk = d.PhotoKeyCamel
		}
		return ClinicDoctorSnapshot{
			Name:     d.Name,
			Title:    d.Title,
			Subtitle: d.Subtitle,
			Bio:      d.Bio,
			PhotoKey: pk,
			Stats:    d.Stats,
		}
	}
	type rawSituation struct {
		XrayKey          string         `json:"xray_key"`
		XrayKeyCamel     string         `json:"xrayKey"`
		ChartTeeth       []string       `json:"chart_teeth"`
		ChartTeethCamel  []string       `json:"chartTeeth"`
		ToothFindings    []ToothFinding `json:"tooth_findings"`
		ToothFindingsCam []ToothFinding `json:"toothFindings"`
		GeneralDiags     []string       `json:"general_diagnoses"`
		GeneralDiagsCam  []string       `json:"generalDiagnoses"`
		Doctor           *rawDoctor     `json:"doctor"`
		Doctors          []rawDoctor    `json:"doctors"`
		TemplateID       string         `json:"template_id"`
		TemplateIDCamel  string         `json:"templateId"`
	}
	var raw rawSituation
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.XrayKey = raw.XrayKey
	if s.XrayKey == "" {
		s.XrayKey = raw.XrayKeyCamel
	}
	s.ChartTeeth = raw.ChartTeeth
	if len(s.ChartTeeth) == 0 {
		s.ChartTeeth = raw.ChartTeethCamel
	}
	s.ToothFindings = raw.ToothFindings
	if len(s.ToothFindings) == 0 {
		s.ToothFindings = raw.ToothFindingsCam
	}
	s.GeneralDiagnoses = raw.GeneralDiags
	if len(s.GeneralDiagnoses) == 0 {
		s.GeneralDiagnoses = raw.GeneralDiagsCam
	}
	s.TemplateID = raw.TemplateID
	if s.TemplateID == "" {
		s.TemplateID = raw.TemplateIDCamel
	}
	if raw.Doctor != nil {
		snap := toSnap(*raw.Doctor)
		s.Doctor = &snap
	}
	if len(raw.Doctors) > 0 {
		s.Doctors = make([]ClinicDoctorSnapshot, 0, len(raw.Doctors))
		for _, rd := range raw.Doctors {
			s.Doctors = append(s.Doctors, toSnap(rd))
		}
	}
	return nil
}

func normalizeDoctorSnapshot(d ClinicDoctorSnapshot) (ClinicDoctorSnapshot, bool) {
	name := strings.TrimSpace(d.Name)
	if name == "" {
		return ClinicDoctorSnapshot{}, false
	}
	var stats []ClinicStatSnapshot
	for _, st := range d.Stats {
		v := strings.TrimSpace(st.Value)
		l := strings.TrimSpace(st.Label)
		if v != "" || l != "" {
			stats = append(stats, ClinicStatSnapshot{Value: v, Label: l})
		}
	}
	return ClinicDoctorSnapshot{
		Name:     name,
		Title:    strings.TrimSpace(d.Title),
		Subtitle: strings.TrimSpace(d.Subtitle),
		Bio:      strings.TrimSpace(d.Bio),
		PhotoKey: strings.TrimSpace(d.PhotoKey),
		Stats:    stats,
	}, true
}

func (s Situation) Normalize() Situation {
	out := Situation{
		XrayKey:    strings.TrimSpace(s.XrayKey),
		TemplateID: strings.TrimSpace(s.TemplateID),
	}
	seenDoc := map[string]struct{}{}
	for _, d := range s.Doctors {
		if norm, ok := normalizeDoctorSnapshot(d); ok {
			key := strings.ToLower(norm.Name)
			if _, dup := seenDoc[key]; !dup {
				seenDoc[key] = struct{}{}
				out.Doctors = append(out.Doctors, norm)
			}
		}
	}
	if s.Doctor != nil {
		if norm, ok := normalizeDoctorSnapshot(*s.Doctor); ok {
			out.Doctor = &norm
			if len(out.Doctors) == 0 {
				out.Doctors = []ClinicDoctorSnapshot{norm}
			}
		}
	}
	if out.Doctor == nil && len(out.Doctors) > 0 {
		first := out.Doctors[0]
		out.Doctor = &first
	}
	seenTooth := map[string]struct{}{}
	for _, t := range s.ChartTeeth {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if _, ok := seenTooth[t]; ok {
			continue
		}
		seenTooth[t] = struct{}{}
		out.ChartTeeth = append(out.ChartTeeth, t)
	}
	for _, f := range s.ToothFindings {
		n := f.Normalize()
		if n.Valid() {
			out.ToothFindings = append(out.ToothFindings, n)
		}
	}
	seenDiag := map[string]struct{}{}
	for _, d := range s.GeneralDiagnoses {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if _, ok := seenDiag[d]; ok {
			continue
		}
		seenDiag[d] = struct{}{}
		out.GeneralDiagnoses = append(out.GeneralDiagnoses, d)
	}
	return out
}

func (s Situation) Diagnoses() []string {
	return append([]string(nil), s.GeneralDiagnoses...)
}

func MergeSituation(diagnoses []string, sit Situation) Situation {
	sit = sit.Normalize()
	seen := map[string]struct{}{}
	for _, d := range sit.GeneralDiagnoses {
		seen[d] = struct{}{}
	}
	for _, d := range diagnoses {
		d = strings.TrimSpace(d)
		if d == "" {
			continue
		}
		if _, ok := seen[d]; ok {
			continue
		}
		seen[d] = struct{}{}
		sit.GeneralDiagnoses = append(sit.GeneralDiagnoses, d)
	}
	return sit
}

// ItemTeeth keeps tooth_number as the first FDI code and teeth as the full set.
func ItemTeeth(tooth *string, teeth []string) (*string, []string) {
	seen := map[string]struct{}{}
	var all []string
	add := func(raw string) {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == ';' || r == ' ' || r == '\t'
		}) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if _, ok := seen[part]; ok {
				continue
			}
			seen[part] = struct{}{}
			all = append(all, part)
		}
	}
	if tooth != nil {
		add(*tooth)
	}
	for _, t := range teeth {
		add(t)
	}
	if len(all) == 0 {
		return nil, nil
	}
	first := all[0]
	return &first, all
}

func CleanStrings(in []string) []string {
	var out []string
	seen := map[string]struct{}{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
