package pdf

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"

	"github.com/treatment-plus/treatment-plus-be/internal/output/app"
	"github.com/treatment-plus/treatment-plus-be/internal/output/domain"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
)

type Renderer struct{}

func NewRenderer() *Renderer { return &Renderer{} }

type doc struct {
	pdf    *fpdf.Fpdf
	snap   domain.Snapshot
	theme  domain.Theme
	copy   domain.Copy
	locale string
	images app.Images
}

func (r *Renderer) Render(_ context.Context, snap domain.Snapshot, images app.Images) ([]byte, int, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AliasNbPages("{nb}")
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddUTF8FontFromBytes("sans", "", fontRegular)
	pdf.AddUTF8FontFromBytes("sans", "B", fontBold)

	effectiveLocale := resolveOutputLocale(snap.Locale, snap.Clinic.Locale)
	d := &doc{
		pdf:    pdf,
		snap:   snap,
		theme:  domain.ThemeFor(firstNonEmpty(snap.Palette, snap.Clinic.Palette)),
		copy:   domain.CopyFor(effectiveLocale),
		locale: effectiveLocale,
		images: images,
	}

	d.pageCover()
	d.pageWelcome()
	d.pagePhoto("welcome-photo", d.images.Cover, d.snap.Clinic.Name)
	d.pageAbout()
	d.pageHighlights()
	d.pageDoctor()
	d.pageSituation()
	d.pageFindings()
	if len(d.snap.Visits) <= 1 {
		d.pageVisit(0, true)
	} else {
		for i := range d.snap.Visits {
			d.pageVisit(i, false)
		}
		d.pageGrandTotal()
	}
	d.pageEducation()
	d.pageAftercare()
	d.pageUltimate()
	d.pageMaterial()
	d.pageResult()
	d.pagePhoto("lab-photo", firstBytes(d.images.Lab, d.images.About, d.images.Cover), firstNonEmpty(d.snap.Clinic.Lab.Title, d.copy.LabTitle))
	d.pageLab()
	d.pageAwards()
	d.pagePhoto("award-photo", d.images.Award, d.copy.AwardsTitle)
	d.pagePhoto("hotel-photo", firstBytes(d.images.Hotel, d.images.Cover, d.images.About), firstNonEmpty(d.snap.Clinic.Hotel.Name, d.copy.HotelTitle))
	d.pageHotel()
	d.pageContact()

	if pdf.Err() {
		return nil, 0, errx.New("pdf_render", pdf.Error().Error(), errx.ErrInvalid)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, 0, errx.New("pdf_render", err.Error(), errx.ErrInvalid)
	}
	return buf.Bytes(), pdf.PageCount(), nil
}

func (d *doc) add() {
	d.pdf.AddPage()
	d.pdf.SetFillColor(d.theme.Paper.R, d.theme.Paper.G, d.theme.Paper.B)
	d.pdf.Rect(0, 0, 210, 297, "F")
}

func (d *doc) pageCover() {
	d.add()
	d.rect(0, 0, 210, 297, d.theme.Primary)
	d.rect(0, 0, 8, 297, d.theme.Accent)
	d.putImage("cover", d.images.Cover, 0, 0, 210, 160)
	d.rect(0, 150, 210, 147, d.theme.Primary)
	d.rect(16, 168, 36, 2, d.theme.Accent)
	d.putImage("logo-cover", d.images.Logo, 16, 178, 28, 28)
	d.setText(domain.RGB{R: 250, G: 248, B: 242})
	d.font("", 11)
	d.pdf.SetXY(16, 214)
	d.pdf.CellFormat(178, 6, d.copy.CoverKicker, "", 0, "L", false, 0, "")
	d.font("B", 28)
	d.pdf.SetXY(16, 224)
	d.pdf.MultiCell(178, 12, firstNonEmpty(d.snap.Clinic.Name, "Clinic"), "", "", false)
	d.font("", 14)
	d.pdf.SetXY(16, 250)
	d.pdf.MultiCell(178, 7, firstNonEmpty(d.snap.Clinic.Slogan, d.snap.Title), "", "", false)
	d.footer()
}

func (d *doc) pageWelcome() {
	d.add()
	d.headerBar(d.copy.WelcomeTitle)
	name := firstNonEmpty(d.snap.Patient.Name, " ")
	body := d.snap.Clinic.WelcomeBody
	if strings.TrimSpace(body) == "" {
		body = fmt.Sprintf(d.copy.WelcomeDefault, name)
	} else if !strings.Contains(body, name) && strings.TrimSpace(name) != "" {
		body = name + ",\n\n" + body
	}
	d.multi(16, 42, 178, 7, "", 12, d.theme.Ink, body)
	d.font("B", 13)
	d.setText(d.theme.Primary)
	d.pdf.SetXY(16, 230)
	d.pdf.CellFormat(178, 7, firstNonEmpty(d.snap.Clinic.SignerName, d.snap.Clinic.Name), "", 0, "L", false, 0, "")
	d.font("", 11)
	d.setText(d.theme.Muted)
	d.pdf.SetXY(16, 237)
	d.pdf.CellFormat(178, 6, d.snap.Clinic.SignerTitle, "", 0, "L", false, 0, "")
	d.footer()
}

func (d *doc) pagePhoto(name string, raw []byte, caption string) {
	d.add()
	d.rect(0, 0, 210, 297, d.theme.Primary)
	d.photoOrPlate(name, raw, 12, 18, 186, 240, caption)
	d.footer()
}

func (d *doc) pageAbout() {
	d.add()
	d.headerBar(d.copy.AboutTitle)
	d.photoOrPlate("about", d.images.About, 16, 40, 178, 110, d.copy.AboutTitle)
	text := strings.TrimSpace(d.snap.Clinic.AboutText)
	welcome := strings.TrimSpace(d.snap.Clinic.WelcomeBody)
	intro := strings.TrimSpace(d.snap.Clinic.Intro)
	// If about text is empty or mistakenly identical to welcome letter, use dedicated clinic about text
	if text == "" || text == welcome || text == intro || text == "—" || text == "-" {
		text = d.copy.AboutDefault
	}
	d.multi(16, 160, 178, 6.5, "", 12, d.theme.Ink, text)
	d.footer()
}

func (d *doc) pageHighlights() {
	d.add()
	d.headerBar(d.copy.HighlightsTitle)
	var validStats []domain.Stat
	for _, st := range d.snap.Clinic.Highlights {
		v := strings.TrimSpace(st.Value)
		if v != "" && v != "—" && v != "-" {
			validStats = append(validStats, st)
		}
	}
	stats := validStats
	if len(stats) == 0 {
		if useRussianCopy(d.locale) {
			stats = []domain.Stat{
				{Value: "15+", Label: "Лет опыта"},
				{Value: "99.4%", Label: "Довольных пациентов"},
				{Value: "12 000+", Label: "Успешных процедур"},
			}
		} else if useEnglishCopy(d.locale) {
			stats = []domain.Stat{
				{Value: "15+", Label: "Years of Experience"},
				{Value: "99.4%", Label: "Patient Satisfaction"},
				{Value: "12,000+", Label: "Successful Treatments"},
				{Value: "3D CAD/CAM", Label: "Digital Smile Design"},
				{Value: "Class A+", Label: "Sterilization Protocol"},
				{Value: "24/7", Label: "Post-Care Support"},
			}
		} else {
			stats = []domain.Stat{
				{Value: "15+", Label: "Yıllık Klinik Deneyim"},
				{Value: "%99.4", Label: "Hasta Memnuniyeti"},
				{Value: "12.000+", Label: "Başarılı Tedavi"},
				{Value: "3D CAD/CAM", Label: "Dijital Tasarım Altyapısı"},
				{Value: "A+ Sınıfı", Label: "Sterilizasyon Protokolü"},
				{Value: "24/7", Label: "Tedavi Sonrası Destek"},
			}
		}
	}
	cols := 3
	cardW, cardH := 56.0, 42.0
	for i, st := range stats {
		if i >= 6 {
			break
		}
		col := i % cols
		row := i / cols
		x := 16 + float64(col)*(cardW+8)
		y := 48 + float64(row)*(cardH+12)
		d.rect(x, y, cardW, cardH, d.theme.Soft)
		d.rect(x, y, 3, cardH, d.theme.Accent)
		d.font("B", 18)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(x+8, y+10)
		d.pdf.CellFormat(cardW-12, 10, st.Value, "", 0, "L", false, 0, "")
		d.font("", 10)
		d.setText(d.theme.Muted)
		d.pdf.SetXY(x+8, y+24)
		d.pdf.MultiCell(cardW-12, 5, st.Label, "", "", false)
	}
	d.footer()
}

func (d *doc) pageDoctor() {
	d.add()
	d.headerBar(d.copy.DoctorTitle)
	doc := d.snap.Clinic.Doctor
	doctorName := firstNonEmpty(doc.Name, d.snap.Clinic.SignerName)
	const photoSize = 48.0
	photoX := (210.0 - photoSize) / 2.0
	d.photoOrPlateContain("doctor-photo", d.images.Doctor, photoX, 38, photoSize, photoSize, doctorName)
	d.font("B", 20)
	d.setText(d.theme.Primary)
	d.pdf.SetXY(16, 94)
	d.pdf.CellFormat(178, 10, doctorName, "", 0, "C", false, 0, "")
	d.font("", 12)
	d.setText(d.theme.Muted)
	d.pdf.SetXY(16, 105)
	d.pdf.CellFormat(178, 7, strings.TrimSpace(doc.Title+"  "+doc.Subtitle), "", 0, "C", false, 0, "")
	bio := strings.TrimSpace(doc.Bio)
	if bio == "" || bio == "—" || bio == "-" {
		if useRussianCopy(d.locale) {
			bio = "Наш ведущий специалист специализируется на эстетической стоматологии, имплантологии и цифровом дизайне улыбки, обеспечивая бережное и индивидуальное лечение."
		} else if useEnglishCopy(d.locale) {
			bio = "Our lead clinician specializes in aesthetic dentistry, implantology, and advanced smile design, dedicated to providing gentle and personalized treatment."
		} else {
			bio = "Kliniğimizin sorumlu hekimi estetik diş hekimliği, implantoloji ve dijital gülüş tasarımı alanlarında uzmanlaşmış olup, hasta konforunu ve klinik mükemmeliyeti esas almaktadır."
		}
	}
	d.multi(16, 118, 178, 6.5, "", 12, d.theme.Ink, bio)
	for i, st := range doc.Stats {
		if i >= 3 {
			break
		}
		x := 16 + float64(i)*60
		d.rect(x, 212, 54, 36, d.theme.Soft)
		d.font("B", 16)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(x+6, 220)
		d.pdf.CellFormat(42, 8, st.Value, "", 0, "L", false, 0, "")
		d.font("", 9)
		d.setText(d.theme.Muted)
		d.pdf.SetXY(x+6, 230)
		d.pdf.MultiCell(42, 4.5, st.Label, "", "", false)
	}
	d.footer()
}

func (d *doc) pageSituation() {
	d.add()
	d.headerBar(d.copy.SituationTitle)
	d.font("", 11)
	d.setText(d.theme.Muted)
	d.pdf.SetXY(16, 38)
	d.pdf.CellFormat(178, 6, d.copy.SituationLead, "", 0, "L", false, 0, "")
	d.odontogram(16, 50, 178, d.snap.Situation.ChartTeeth, d.snap.Situation.ToothFindings)
	xrayFallback := "Röntgen görüntüsü bulunmamaktadır"
	if useRussianCopy(d.locale) {
		xrayFallback = "Рентгеновский снимок отсутствует"
	} else if useEnglishCopy(d.locale) {
		xrayFallback = "No X-ray image available"
	}
	d.photoOrPlate("xray", d.images.Xray, 16, 100, 178, 150, xrayFallback)
	d.footer()
}

func (d *doc) pageFindings() {
	d.add()
	d.headerBar(d.copy.FindingsTitle)
	d.legend(16, 38)
	d.findingRow(16, 54, upper[:8])
	d.findingRow(16, 90, upper[8:])
	d.findingRow(16, 126, lower[:8])
	d.findingRow(16, 162, lower[8:])
	diags := d.snap.Situation.GeneralDiagnoses
	if len(diags) == 0 {
		diags = d.snap.Diagnoses
	}
	if len(diags) > 0 {
		d.font("B", 11)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(16, 206)
		d.pdf.CellFormat(178, 7, strings.Join(diags, " · "), "", 0, "L", false, 0, "")
	}
	d.footer()
}

func (d *doc) legend(x, y float64) {
	items := []struct {
		c domain.RGB
		l string
	}{
		{domain.RGB{R: 180, G: 210, B: 170}, d.copy.Intact},
		{d.theme.Accent, d.copy.Planned},
		{domain.RGB{R: 220, G: 80, B: 80}, d.copy.Missing},
		{domain.RGB{R: 90, G: 160, B: 220}, d.copy.Filled},
		{d.theme.Primary, d.copy.Crown},
	}
	for i, it := range items {
		d.rect(x+float64(i)*35, y, 5, 5, it.c)
		d.font("", 8)
		d.setText(d.theme.Ink)
		d.pdf.SetXY(x+float64(i)*35+7, y-0.5)
		d.pdf.CellFormat(27, 6, it.l, "", 0, "L", false, 0, "")
	}
}

func (d *doc) toothFindingAndStatus(tooth string) (label string, note string, statusColor domain.RGB) {
	f := d.snap.Finding(tooth)
	rawStatus := strings.ToLower(strings.TrimSpace(f.Status))
	note = strings.TrimSpace(f.Note)

	switch rawStatus {
	case "missing":
		return d.copy.Missing, note, domain.RGB{R: 220, G: 80, B: 80}
	case "filled":
		return d.copy.Filled, note, domain.RGB{R: 90, G: 160, B: 220}
	case "caries":
		return d.copy.Caries, note, domain.RGB{R: 217, G: 119, B: 6}
	case "root_canal":
		return d.copy.RootCanal, note, domain.RGB{R: 168, G: 85, B: 247}
	case "implant":
		return d.copy.Implant, note, domain.RGB{R: 20, G: 184, B: 166}
	case "crown":
		return d.copy.Crown, note, d.theme.Primary
	case "bridge":
		return d.copy.Bridge, note, domain.RGB{R: 99, G: 102, B: 241}
	case "intact":
		return d.copy.Intact, note, domain.RGB{R: 180, G: 210, B: 170}
	default:
		return d.copy.Intact, note, domain.RGB{R: 180, G: 210, B: 170}
	}
}

func (d *doc) findingRow(x, y float64, teeth []string) {
	w := 178.0 / float64(len(teeth))
	for i, t := range teeth {
		label, note, statusColor := d.toothFindingAndStatus(t)
		cx := x + float64(i)*w
		d.rect(cx, y, w-1.5, 30, d.theme.Soft)
		d.rect(cx, y, w-1.5, 3, statusColor)
		d.font("B", 9)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(cx, y+4)
		d.pdf.CellFormat(w-1.5, 5, t, "", 0, "C", false, 0, "")
		d.font("", 7.5)
		d.setText(d.theme.Ink)
		d.pdf.SetXY(cx, y+10.5)
		d.pdf.CellFormat(w-1.5, 5, label, "", 0, "C", false, 0, "")
		d.font("", 6.5)
		d.setText(d.theme.Muted)
		d.pdf.SetXY(cx, y+16.5)
		d.pdf.MultiCell(w-1.5, 3.5, note, "", "C", false)
	}
}

func formatVisitDate(iso string) string {
	trimmed := strings.TrimSpace(iso)
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, "-")
	if len(parts) == 3 && len(parts[0]) == 4 {
		return parts[2] + "." + parts[1] + "." + parts[0]
	}
	return trimmed
}

func (d *doc) pageVisit(index int, includeGrandSummary bool) {
	d.add()
	title := fmt.Sprintf("%d. %s", index+1, d.copy.VisitTitle)
	var visit domain.Visit
	if index >= 0 && index < len(d.snap.Visits) {
		visit = d.snap.Visits[index]
		if strings.TrimSpace(visit.Title) != "" {
			title = visit.Title
		}
	}

	if strings.TrimSpace(visit.PhaseLabel) != "" {
		title = visit.PhaseLabel + " · " + title
	}
	d.headerBar(title)

	// Visit Date line right below header bar if provided
	odontogramY := 38.0
	if dateStr := formatVisitDate(visit.VisitDate); dateStr != "" {
		d.font("B", 9.5)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(16, 36)
		d.pdf.CellFormat(178, 5.5, d.copy.VisitDate+": "+dateStr, "", 0, "L", false, 0, "")
		odontogramY = 43.0
	}

	var items []domain.Item
	if index >= 0 && index < len(d.snap.Visits) {
		items = d.snap.ItemsForVisit(visit.Title)
	}
	if len(items) == 0 && len(d.snap.Visits) <= 1 {
		items = d.snap.Items
	}

	// Highlight teeth treated in this visit on top of the doctor's diagnosis findings
	visitTeeth := append([]string(nil), visit.ChartTeeth...)
	for _, it := range items {
		if it.ToothNumber != nil {
			for _, t := range strings.FieldsFunc(*it.ToothNumber, func(r rune) bool {
				return r == ',' || r == ';' || r == ' ' || r == '\t'
			}) {
				if trimmed := strings.TrimSpace(t); trimmed != "" {
					visitTeeth = append(visitTeeth, trimmed)
				}
			}
		}
		for _, tStr := range it.Teeth {
			for _, t := range strings.FieldsFunc(tStr, func(r rune) bool {
				return r == ',' || r == ';' || r == ' ' || r == '\t'
			}) {
				if trimmed := strings.TrimSpace(t); trimmed != "" {
					visitTeeth = append(visitTeeth, trimmed)
				}
			}
		}
	}
	d.odontogram(16, odontogramY, 178, visitTeeth, d.snap.Situation.ToothFindings)

	d.itemTable(16, odontogramY+44, items, index, includeGrandSummary)

	if strings.TrimSpace(visit.HealingNote) != "" {
		noteY := 248.0
		d.rect(16, noteY, 178, 22, d.theme.Soft)
		d.rect(16, noteY, 2.5, 22, d.theme.Accent)
		d.font("B", 9.5)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(21, noteY+2.5)
		d.pdf.CellFormat(170, 5, d.copy.VisitNotes, "", 0, "L", false, 0, "")
		d.multi(21, noteY+8, 170, 4.2, "", 8.5, d.theme.Ink, visit.HealingNote)
	}
	d.footer()
}

func (d *doc) pageGrandTotal() {
	d.add()
	d.headerBar(d.copy.SummaryTitle)

	x := 16.0
	y := 42.0

	// Table Header
	d.rect(x, y, 178, 8, d.theme.Primary)
	d.font("B", 8.5)
	d.setText(domain.RGB{R: 250, G: 248, B: 242})
	d.pdf.SetXY(x+3, y+1.8)
	d.pdf.CellFormat(104, 4.5, d.copy.VisitTitle, "", 0, "L", false, 0, "")
	d.pdf.SetXY(x+107, y+1.8)
	d.pdf.CellFormat(32, 4.5, d.copy.VisitDate, "", 0, "C", false, 0, "")
	d.pdf.SetXY(x+139, y+1.8)
	d.pdf.CellFormat(36, 4.5, d.copy.Line, "", 0, "R", false, 0, "")

	rowY := y + 9.5
	for i, v := range d.snap.Visits {
		vTitle := strings.TrimSpace(v.Title)
		if vTitle == "" {
			vTitle = fmt.Sprintf("%d. %s", i+1, d.copy.VisitTitle)
		}
		vItems := d.snap.ItemsForVisit(v.Title)
		var vSub int64
		for _, it := range vItems {
			if !it.IsPackage {
				vSub += it.LineTotal
			}
		}
		vDate := formatVisitDate(v.VisitDate)
		if vDate == "" {
			vDate = "-"
		}

		rowH := 9.0
		if strings.TrimSpace(v.HealingNote) != "" {
			rowH = 14.0
		}
		if i%2 == 0 {
			d.rect(x, rowY-1, 178, rowH, d.theme.Soft)
		}
		d.font("B", 9)
		d.setText(d.theme.Ink)
		d.pdf.SetXY(x+3, rowY)
		d.pdf.CellFormat(104, 5.5, vTitle, "", 0, "L", false, 0, "")

		d.font("", 8.5)
		d.setText(d.theme.Muted)
		d.pdf.SetXY(x+107, rowY)
		d.pdf.CellFormat(32, 5.5, vDate, "", 0, "C", false, 0, "")

		d.font("B", 9)
		d.setText(d.theme.Ink)
		d.pdf.SetXY(x+139, rowY)
		d.pdf.CellFormat(36, 5.5, formatMoney(vSub, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")

		if note := strings.TrimSpace(v.HealingNote); note != "" {
			d.font("", 7.5)
			d.setText(d.theme.Muted)
			d.pdf.SetXY(x+3, rowY+5.5)
			d.pdf.CellFormat(134, 4.5, note, "", 0, "L", false, 0, "")
		}
		rowY += rowH + 1.5
		if rowY > 188 {
			break
		}
	}

	// Subtotal, Discounts, Grand Total section
	totalsY := rowY + 8
	if totalsY < 185 {
		totalsY = 185
	}
	d.rect(x, totalsY, 178, 0.5, d.theme.Soft)
	totalsY += 5

	d.font("", 9.5)
	d.setText(d.theme.Ink)
	d.pdf.SetXY(x+76, totalsY)
	d.pdf.CellFormat(66, 6, d.copy.Subtotal, "", 0, "L", false, 0, "")
	d.pdf.CellFormat(36, 6, formatMoney(d.snap.Totals.Subtotal, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
	totalsY += 7

	if len(d.snap.Discounts) > 0 {
		d.font("B", 8.5)
		d.setText(domain.RGB{R: 16, G: 120, B: 75})
		d.pdf.SetXY(x+76, totalsY)
		d.pdf.CellFormat(102, 5, d.copy.DiscountsTitle, "", 0, "L", false, 0, "")
		totalsY += 5.5
		d.font("", 9)
		for _, disc := range d.snap.Discounts {
			label := strings.TrimSpace(disc.Label)
			if label == "" {
				label = d.copy.Discount
			}
			d.pdf.SetXY(x+76, totalsY)
			d.pdf.CellFormat(66, 5.5, label, "", 0, "L", false, 0, "")
			d.pdf.CellFormat(36, 5.5, "- "+formatMoney(disc.Amount, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
			totalsY += 6
		}
	} else if d.snap.Totals.Discount > 0 {
		d.font("", 9)
		d.setText(domain.RGB{R: 16, G: 120, B: 75})
		d.pdf.SetXY(x+76, totalsY)
		d.pdf.CellFormat(66, 5.5, d.copy.Discount, "", 0, "L", false, 0, "")
		d.pdf.CellFormat(36, 5.5, "- "+formatMoney(d.snap.Totals.Discount, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
		totalsY += 6.5
	}

	totalsY += 2
	d.rect(x+74, totalsY, 104, 10, d.theme.Primary)
	d.font("B", 11)
	d.setText(domain.RGB{R: 250, G: 248, B: 242})
	d.pdf.SetXY(x+78, totalsY+2)
	d.pdf.CellFormat(62, 6, d.copy.Grand, "", 0, "L", false, 0, "")
	d.pdf.CellFormat(34, 6, formatMoney(d.snap.Totals.Grand, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")

	d.footer()
}

func (d *doc) itemTable(x, y float64, items []domain.Item, pageIndex int, isFinal bool) {
	d.rect(x, y, 178, 7.5, d.theme.Primary)
	d.font("B", 8)
	d.setText(domain.RGB{R: 250, G: 248, B: 242})
	d.pdf.SetXY(x+2, y+1.5)
	d.pdf.CellFormat(70, 4.5, d.copy.EducationTitle, "", 0, "L", false, 0, "")
	d.pdf.SetXY(x+72, y+1.5)
	d.pdf.CellFormat(28, 4.5, d.copy.Teeth, "", 0, "L", false, 0, "")
	d.pdf.SetXY(x+100, y+1.5)
	d.pdf.CellFormat(16, 4.5, d.copy.Qty, "", 0, "R", false, 0, "")
	d.pdf.SetXY(x+116, y+1.5)
	d.pdf.CellFormat(30, 4.5, d.copy.Unit, "", 0, "R", false, 0, "")
	d.pdf.SetXY(x+146, y+1.5)
	d.pdf.CellFormat(30, 4.5, d.copy.Line, "", 0, "R", false, 0, "")

	var sub int64
	for _, it := range items {
		if !it.IsPackage {
			sub += it.LineTotal
		}
	}
	rowY := y + 8.5
	for i, it := range items {
		if i >= 14 {
			break
		}
		if i%2 == 0 {
			d.rect(x, rowY-0.5, 178, 7, d.theme.Soft)
		}
		d.font("", 8)
		d.setText(d.theme.Ink)
		name := it.TreatmentName
		if it.IsPackage {
			name += " (" + d.copy.Package + ")"
		}
		d.pdf.SetXY(x+2, rowY)
		d.pdf.CellFormat(70, 6, name, "", 0, "L", false, 0, "")

		// Deduplicate teeth numbers cleanly
		var teethList []string
		seenT := map[string]struct{}{}
		for _, tStr := range it.Teeth {
			for _, t := range strings.FieldsFunc(tStr, func(r rune) bool {
				return r == ',' || r == ';' || r == ' ' || r == '\t'
			}) {
				t = strings.TrimSpace(t)
				if t == "" {
					continue
				}
				if _, ok := seenT[t]; ok {
					continue
				}
				seenT[t] = struct{}{}
				teethList = append(teethList, t)
			}
		}
		if len(teethList) == 0 && it.ToothNumber != nil {
			for _, t := range strings.FieldsFunc(*it.ToothNumber, func(r rune) bool {
				return r == ',' || r == ';' || r == ' ' || r == '\t'
			}) {
				t = strings.TrimSpace(t)
				if t == "" {
					continue
				}
				if _, ok := seenT[t]; ok {
					continue
				}
				seenT[t] = struct{}{}
				teethList = append(teethList, t)
			}
		}
		teethText := strings.Join(teethList, ", ")
		d.pdf.SetXY(x+72, rowY)
		d.pdf.CellFormat(28, 6, teethText, "", 0, "L", false, 0, "")

		d.pdf.SetXY(x+100, rowY)
		d.pdf.CellFormat(16, 6, fmt.Sprintf("%d", it.Quantity), "", 0, "R", false, 0, "")
		d.pdf.SetXY(x+116, rowY)
		d.pdf.CellFormat(30, 6, formatMoney(it.UnitPrice, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
		d.pdf.SetXY(x+146, rowY)
		d.pdf.CellFormat(30, 6, formatMoney(it.LineTotal, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
		rowY += 7
	}

	totalsY := 212.0
	if !isFinal {
		// On multi-visit session pages, ONLY print this session's subtotal
		d.font("B", 9.5)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(x+80, totalsY+12)
		label := fmt.Sprintf("%d. %s %s", pageIndex+1, d.copy.VisitTitle, d.copy.Subtotal)
		d.pdf.CellFormat(66, 6, label, "", 0, "L", false, 0, "")
		d.pdf.CellFormat(32, 6, formatMoney(sub, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
	} else {
		// Single-visit plan: show subtotal, itemized discounts, and grand total on the same page
		d.font("", 8.5)
		d.setText(d.theme.Ink)

		d.pdf.SetXY(x+80, totalsY)
		d.pdf.CellFormat(66, 5, d.copy.Subtotal, "", 0, "L", false, 0, "")
		d.pdf.CellFormat(32, 5, formatMoney(d.snap.Totals.Subtotal, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
		totalsY += 5.5

		if len(d.snap.Discounts) > 0 {
			d.setText(domain.RGB{R: 16, G: 120, B: 75})
			for _, disc := range d.snap.Discounts {
				label := strings.TrimSpace(disc.Label)
				if label == "" {
					label = d.copy.Discount
				}
				d.pdf.SetXY(x+80, totalsY)
				d.pdf.CellFormat(66, 5, label, "", 0, "L", false, 0, "")
				d.pdf.CellFormat(32, 5, "- "+formatMoney(disc.Amount, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
				totalsY += 5.2
			}
		} else if d.snap.Totals.Discount > 0 {
			d.setText(domain.RGB{R: 16, G: 120, B: 75})
			d.pdf.SetXY(x+80, totalsY)
			d.pdf.CellFormat(66, 5, d.copy.Discount, "", 0, "L", false, 0, "")
			d.pdf.CellFormat(32, 5, "- "+formatMoney(d.snap.Totals.Discount, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
			totalsY += 5.5
		}

		d.font("B", 10.5)
		d.setText(d.theme.Primary)
		d.rect(x+80, totalsY, 98, 7.5, d.theme.Soft)
		d.pdf.SetXY(x+82, totalsY+1)
		d.pdf.CellFormat(64, 5.5, d.copy.Grand, "", 0, "L", false, 0, "")
		d.pdf.CellFormat(30, 5.5, formatMoney(d.snap.Totals.Grand, d.snap.Currency, d.locale), "", 0, "R", false, 0, "")
	}
}

func (d *doc) pageEducation() {
	d.add()
	d.headerBar(d.copy.EducationTitle)
	d.multi(16, 48, 178, 7, "", 13, d.theme.Ink, d.copy.EducationBody)
	d.footer()
}

func (d *doc) pageAftercare() {
	d.add()
	d.headerBar(d.copy.AftercareTitle)
	d.multi(16, 48, 178, 7, "", 13, d.theme.Ink, d.copy.AftercareBody)
	d.footer()
}

func (d *doc) pageUltimate() {
	d.add()
	d.headerBar(d.copy.UltimateTitle)
	d.multi(16, 48, 178, 7, "", 13, d.theme.Ink, d.copy.UltimateBody)

	// Clickable "ŞİMDİ İZLE" / "WATCH NOW" button linking directly to the 3D simulation
	btnX, btnY, btnW, btnH := 16.0, 108.0, 74.0, 15.0
	d.rect(btnX, btnY, btnW, btnH, domain.RGB{R: 244, G: 123, B: 0})
	d.font("B", 13)
	d.setText(domain.RGB{R: 255, G: 255, B: 255})
	d.pdf.SetXY(btnX, btnY+3.5)
	label := firstNonEmpty(d.copy.WatchNow, "ŞİMDİ İZLE")
	simURL := strings.TrimSpace(d.snap.SimulationURL)
	if simURL == "" {
		simURL = "/viz/demo-preview"
	}
	d.pdf.CellFormat(btnW, 8, label, "", 0, "C", false, 0, simURL)
	d.pdf.LinkString(btnX, btnY, btnW, btnH, simURL)

	d.footer()
}

func (d *doc) pageMaterial() {
	d.add()
	d.headerBar(d.copy.MaterialTitle)
	d.multi(16, 48, 178, 7, "", 13, d.theme.Ink, d.copy.MaterialBody)
	d.footer()
}

func (d *doc) pageResult() {
	d.add()
	d.headerBar(d.copy.ResultTitle)
	if len(d.images.Smile) > 0 {
		d.photoOrPlate("result", d.images.Smile, 16, 40, 178, 200, d.copy.ResultTitle)
	} else {
		// Custom aesthetic smile design plate (never repeat the clinic reception photo!)
		d.rect(16, 40, 178, 230, d.theme.Soft)
		d.rect(16, 40, 4, 230, d.theme.Accent)

		d.font("B", 16)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(26, 52)
		if useRussianCopy(d.locale) {
			d.pdf.CellFormat(160, 8, "Индивидуальный цифровой дизайн улыбки", "", 0, "L", false, 0, "")
			d.font("", 11)
			d.setText(d.theme.Muted)
			d.pdf.SetXY(26, 62)
			d.pdf.CellFormat(160, 6, "Эстетическая гармония, баланс лица и биосовместимая функция", "", 0, "L", false, 0, "")
			d.multi(26, 76, 158, 6, "", 11, d.theme.Ink,
				"Преображение вашей улыбки планируется с учётом золотого сечения, динамики губ и симметрии лица. Целевая форма зубов, естественная прозрачность и точный прикус создают здоровую и гармоничную улыбку.")
		} else if useEnglishCopy(d.locale) {
			d.pdf.CellFormat(160, 8, "Personalized Digital Smile Design", "", 0, "L", false, 0, "")
			d.font("", 11)
			d.setText(d.theme.Muted)
			d.pdf.SetXY(26, 62)
			d.pdf.CellFormat(160, 6, "Aesthetic harmony, facial balance, and bio-compatible function", "", 0, "L", false, 0, "")
			d.multi(26, 76, 158, 6, "", 11, d.theme.Ink,
				"Your smile transformation is planned in accordance with the golden ratio, your lip dynamics, and facial symmetry. The targeted morphology, natural translucency, and precise alignment are designed to achieve a healthy, confident, and timeless smile.")
		} else {
			d.pdf.CellFormat(160, 8, "Kişiye Özel Dijital Gülüş Tasarımı", "", 0, "L", false, 0, "")
			d.font("", 11)
			d.setText(d.theme.Muted)
			d.pdf.SetXY(26, 62)
			d.pdf.CellFormat(160, 6, "Yüz hatları ile uyumlu, estetik ve biyouyumlu hedef sonuç", "", 0, "L", false, 0, "")
			d.multi(26, 76, 158, 6, "", 11, d.theme.Ink,
				"Gülüş tasarımınız; yüz oranlarınız, dudak hareketleriniz ve altın oran prensipleri temel alınarak planlanmıştır. Tedavi sonunda hedeflenen diş formu, doğal ışık geçirgenliği ve çene kapanış dengesi bu kişiselleştirilmiş simülasyon doğrultusunda hayata geçirilecektir.")
		}

		cards := []struct {
			t string
			d string
		}{
			{"Altın Oran & Simetri", "Gülüş hattı, dudak kavisi ve yüz morfolojisi ile kusursuz estetik oran."},
			{"Doğal Doku & Renk", "Doğal diş minesinin ışık yansımasını taklit eden estetik seramik restorasyonlar."},
			{"Fonksiyonel Uyum", "Konforlu çiğneme, dengeli çene kapanışı ve uzun ömürlü stabilite."},
		}
		if useRussianCopy(d.locale) {
			cards = []struct {
				t string
				d string
			}{
				{"Золотое сечение", "Эстетическая линия улыбки, согласованная с контуром губ и пропорциями лица."},
				{"Естественный цвет", "Керамика высокой прозрачности, передающая естественный блеск эмали."},
				{"Функциональный прикус", "Сбалансированный прикус для комфорта и долгосрочной стабильности."},
			}
		} else if useEnglishCopy(d.locale) {
			cards = []struct {
				t string
				d string
			}{
				{"Golden Proportion", "Aesthetic alignment tuned to your lip curve and facial proportions."},
				{"Vital Texture & Shade", "High-translucency ceramics mimicking natural enamel reflection."},
				{"Functional Occlusion", "Balanced bite dynamics for maximum comfort and long-term durability."},
			}
		}

		for i, c := range cards {
			y := 125.0 + float64(i)*38.0
			d.rect(26, y, 158, 30, domain.RGB{R: 255, G: 255, B: 255})
			d.rect(26, y, 2.5, 30, d.theme.Accent)
			d.font("B", 11)
			d.setText(d.theme.Primary)
			d.pdf.SetXY(34, y+4)
			d.pdf.CellFormat(146, 6, c.t, "", 0, "L", false, 0, "")
			d.font("", 9.5)
			d.setText(d.theme.Ink)
			d.pdf.SetXY(34, y+12)
			d.pdf.MultiCell(146, 5, c.d, "", "", false)
		}

		d.font("B", 10)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(26, 248)
		footerMsg := "Kliniğimiz, planlanan tedavi aşamalarında bu hedeflenen gülüş mimarisini eksiksiz uygulamayı taahhüt eder."
		if useRussianCopy(d.locale) {
			footerMsg = "Наша клиническая команда реализует этот дизайн улыбки на каждом запланированном этапе."
		} else if useEnglishCopy(d.locale) {
			footerMsg = "Our clinical team is committed to realizing this targeted smile design across each sequenced visit."
		}
		d.pdf.CellFormat(158, 6, footerMsg, "", 0, "C", false, 0, "")
	}
	d.footer()
}

func (d *doc) pageLab() {
	d.add()
	d.headerBar(firstNonEmpty(d.snap.Clinic.Lab.Title, d.copy.LabTitle))
	text := strings.TrimSpace(d.snap.Clinic.Lab.Text)
	if text == "" || text == "—" || text == "-" {
		text = d.copy.LabDefault
	}
	d.multi(16, 42, 178, 6.5, "", 12, d.theme.Ink, text)
	var validLabStats []domain.Stat
	for _, st := range d.snap.Clinic.Lab.Stats {
		v := strings.TrimSpace(st.Value)
		if v != "" && v != "—" && v != "-" {
			validLabStats = append(validLabStats, st)
		}
	}
	stats := validLabStats
	if len(stats) == 0 {
		if useRussianCopy(d.locale) {
			stats = []domain.Stat{
				{Value: "Микрон", Label: "Точность CAD/CAM"},
				{Value: "Класс A+", Label: "Биосовместимый цирконий"},
				{Value: "100%", Label: "Цифровой протокол"},
			}
		} else if useEnglishCopy(d.locale) {
			stats = []domain.Stat{
				{Value: "Micron", Label: "CAD/CAM Precision"},
				{Value: "Class A+", Label: "Biocompatible Zirconia"},
				{Value: "100%", Label: "Digital Workflow"},
			}
		} else {
			stats = []domain.Stat{
				{Value: "Mikron", Label: "CAD/CAM Hassasiyeti"},
				{Value: "A+ Kalite", Label: "Biyouyumlu Zirkonyum"},
				{Value: "%100", Label: "Dijital İş Akışı"},
			}
		}
	}
	for i, st := range stats {
		if i >= 3 {
			break
		}
		x := 16 + float64(i)*60
		d.rect(x, 200, 54, 40, d.theme.Soft)
		d.font("B", 16)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(x+6, 210)
		d.pdf.CellFormat(42, 8, st.Value, "", 0, "L", false, 0, "")
		d.font("", 9)
		d.setText(d.theme.Muted)
		d.pdf.SetXY(x+6, 220)
		d.pdf.MultiCell(42, 4.5, st.Label, "", "", false)
	}
	d.footer()
}

func (d *doc) pageAwards() {
	d.add()
	d.headerBar(d.copy.AwardsTitle)
	body := strings.TrimSpace(d.snap.Clinic.Awards.Text)
	if body == "" || body == "—" || body == "-" || strings.Contains(body, "Treatment Plus standart markasıdır") || strings.Contains(body, "standard mark") {
		body = d.copy.AwardsDefault
	}
	d.multi(16, 42, 178, 6.5, "", 12, d.theme.Ink, body)
	d.photoOrPlate("award-inline", d.images.Award, 40, 120, 130, 130, d.copy.AwardsTitle)
	d.footer()
}

func (d *doc) pageHotel() {
	d.add()
	d.headerBar(firstNonEmpty(d.snap.Clinic.Hotel.Name, d.copy.HotelTitle))
	text := strings.TrimSpace(d.snap.Clinic.Hotel.Text)
	if text == "" || text == "—" || text == "-" {
		text = d.copy.HotelDefault
	}
	d.multi(16, 42, 178, 6.5, "", 12, d.theme.Ink, text)

	var stats []domain.Stat
	if useRussianCopy(d.locale) {
		stats = []domain.Stat{
			{Value: "VIP", Label: "Трансфер аэропорт и клиника"},
			{Value: "4 и 5*", Label: "Партнёрские отели"},
			{Value: "Консьерж", Label: "Личный координатор"},
		}
	} else if useEnglishCopy(d.locale) {
		stats = []domain.Stat{
			{Value: "VIP", Label: "Airport & Clinic Transfers"},
			{Value: "4 & 5 Star", Label: "Partner Luxury Hotels"},
			{Value: "Concierge", Label: "Personal Patient Guide"},
		}
	} else {
		stats = []domain.Stat{
			{Value: "VIP", Label: "Havalimanı & Klinik Transferi"},
			{Value: "4 & 5 Yıldız", Label: "Seçkin Anlaşmalı Oteller"},
			{Value: "Rehber", Label: "Kişisel Tedavi Rehberliği"},
		}
	}
	for i, st := range stats {
		if i >= 3 {
			break
		}
		x := 16 + float64(i)*60
		d.rect(x, 200, 54, 40, d.theme.Soft)
		d.font("B", 16)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(x+6, 210)
		d.pdf.CellFormat(42, 8, st.Value, "", 0, "L", false, 0, "")
		d.font("", 9)
		d.setText(d.theme.Muted)
		d.pdf.SetXY(x+6, 220)
		d.pdf.MultiCell(42, 4.5, st.Label, "", "", false)
	}
	d.footer()
}

func (d *doc) pageContact() {
	d.add()
	d.headerBar(d.copy.ContactTitle)
	d.putImage("logo-contact", d.images.Logo, 16, 42, 28, 28)
	d.font("B", 18)
	d.setText(d.theme.Primary)
	d.pdf.SetXY(50, 44)
	d.pdf.CellFormat(144, 8, firstNonEmpty(d.snap.Clinic.Name, "Clinic"), "", 0, "L", false, 0, "")
	d.font("", 11)
	d.setText(d.theme.Muted)
	d.pdf.SetXY(50, 54)
	d.pdf.CellFormat(144, 6, d.snap.Clinic.Slogan, "", 0, "L", false, 0, "")

	rows := [][2]string{
		{d.copy.Address, d.snap.Clinic.Address},
		{d.copy.Phone, d.snap.Clinic.Phone},
		{d.copy.Email, d.snap.Clinic.Email},
		{d.copy.Website, d.snap.Clinic.Website},
		{d.copy.Hours, d.snap.Clinic.Hours},
	}
	y := 76.0
	for _, row := range rows {
		if strings.TrimSpace(row[1]) == "" {
			continue
		}
		d.font("B", 10)
		d.setText(d.theme.Primary)
		d.pdf.SetXY(16, y)
		d.pdf.CellFormat(36, 6, row[0], "", 0, "L", false, 0, "")
		d.font("", 10)
		d.setText(d.theme.Ink)
		d.pdf.SetXY(54, y)
		d.pdf.MultiCell(140, 5, row[1], "", "", false)
		y += 11
	}

	legal := strings.TrimSpace(d.snap.Clinic.Legal)
	if legal != "" {
		clinicName := firstNonEmpty(d.snap.Clinic.Name, d.snap.Clinic.SignerName, d.snap.Clinic.Doctor.Name, "Kliniğimiz")
		legal = strings.ReplaceAll(legal, "[Klinik/Hekim Adı]", clinicName)
		legal = strings.ReplaceAll(legal, "[Klinik/Hekim Adı", clinicName)
		legal = strings.ReplaceAll(legal, "[Klinik Adı]", clinicName)
		legal = strings.ReplaceAll(legal, "[Hekim Adı]", clinicName)

		d.rect(16, y+4, 178, 0.5, d.theme.Soft)
		d.multi(16, y+8, 178, 3.8, "", 7.5, d.theme.Muted, legal)
	}
	d.footer()
}

func firstBytes(a, b, c []byte) []byte {
	if len(a) > 0 {
		return a
	}
	if len(b) > 0 {
		return b
	}
	return c
}

func useRussianCopy(locale string) bool { return domain.UseRussianCopy(locale) }

func resolveOutputLocale(planLoc, clinicLoc string) string {
	if p := strings.ToLower(strings.TrimSpace(planLoc)); p != "" {
		return p
	}
	if c := strings.ToLower(strings.TrimSpace(clinicLoc)); c != "" {
		return c
	}
	return "tr"
}
