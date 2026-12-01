package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/treatment-plus/treatment-plus-be/internal/shared/errx"
	"github.com/treatment-plus/treatment-plus-be/internal/shared/id"
)

const (
	CurrentTermsVersion       = "1.0.0"
	CurrentTermsEffectiveDate = "2026-12-01"
)

type TermsSection struct {
	ID      string
	Heading string
	Body    string
}

type TermsDocument struct {
	Version       string
	EffectiveDate string
	Locale        string
	SHA256        string
	Title         string
	Summary       string
	Sections      []TermsSection
}

type TermsAcceptance struct {
	ID          id.ID
	UserID      id.ID
	WorkspaceID id.ID
	Version     string
	Locale      string
	SHA256      string
	AcceptedIP  string
	UserAgent   string
	AcceptedAt  time.Time
}

type TermsStatus struct {
	AcceptedVersion   string
	AcceptedAt        *time.Time
	CurrentVersion    string
	NeedsReacceptance bool
}

func NormalizeTermsLocale(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "en":
		return "en"
	default:
		return "tr"
	}
}

func CurrentTerms(locale string) TermsDocument {
	loc := NormalizeTermsLocale(locale)
	var doc TermsDocument
	if loc == "en" {
		doc = termsEN()
	} else {
		doc = termsTR()
	}
	doc.Version = CurrentTermsVersion
	doc.EffectiveDate = CurrentTermsEffectiveDate
	doc.Locale = loc
	doc.SHA256 = computeTermsHash(doc)
	return doc
}

func ValidateTermsAcceptance(accepted bool, version, locale string) (TermsDocument, error) {
	if !accepted {
		return TermsDocument{}, errx.New(
			"terms_not_accepted",
			"membership and usage agreement must be accepted",
			errx.ErrInvalid,
		)
	}
	if strings.TrimSpace(version) != CurrentTermsVersion {
		return TermsDocument{}, errx.New(
			"terms_version_mismatch",
			"membership agreement version is outdated or invalid; please review and accept the latest version",
			errx.ErrInvalid,
		)
	}
	return CurrentTerms(locale), nil
}

func computeTermsHash(doc TermsDocument) string {
	h := sha256.New()
	h.Write([]byte(doc.Version))
	h.Write([]byte("\n"))
	h.Write([]byte(doc.Locale))
	h.Write([]byte("\n"))
	h.Write([]byte(doc.Title))
	h.Write([]byte("\n"))
	for _, s := range doc.Sections {
		h.Write([]byte(s.ID))
		h.Write([]byte("\n"))
		h.Write([]byte(s.Heading))
		h.Write([]byte("\n"))
		h.Write([]byte(s.Body))
		h.Write([]byte("\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func termsTR() TermsDocument {
	return TermsDocument{
		Title:   "Treatment Plus Üyelik ve Kullanım Sözleşmesi",
		Summary: "Platform kullanımı, fikri mülkiyetin korunması, yetkisiz/tekrarlı kullanım yasağı ve hukuki yaptırımlara ilişkin bağlayıcı koşullar.",
		Sections: []TermsSection{
			{
				ID:      "parties_and_scope",
				Heading: "1. Taraflar ve Kapsam",
				Body:    "İşbu Üyelik ve Kullanım Sözleşmesi, Treatment Plus platformuna ('Platform') üye olan klinik veya bireysel kullanıcı ('Kullanıcı') ile Platform sağlayıcısı arasında akdedilmiştir. Kullanıcı, üyelik oluşturarak veya Platformu kullanmaya devam ederek işbu sözleşmenin tüm hükümlerini okuduğunu, anladığını ve kabul ettiğini beyan eder.",
			},
			{
				ID:      "intellectual_property_anti_theft",
				Heading: "2. Fikri Mülkiyet Hakları ve İçerik/Tasarım Hırsızlığının Önlenmesi",
				Body:    "Platform bünyesinde sunulan yazılım kaynak kodları, arayüz tasarımları, PDF sunum şablonları, 3D diş simülasyonları ve animasyonları, görsel varlıklar, veri yapıları ve tüm içeriklerin fikri ve sınai mülkiyet hakları münhasıran Platform sağlayıcısına aittir. Kullanıcı; bu unsurları kısmen veya tamamen kopyalayamaz, tersine mühendisliğe tabi tutamaz, kaynak veya görsel kazıma (scraping) yapamaz, izinsiz çoğaltamaz, başka bir sistemde yeniden kullanamaz, üçüncü kişilere devredemez, satamaz veya kendi ürünü gibi sunamaz.",
			},
			{
				ID:      "unauthorized_and_repeated_use",
				Heading: "3. Hesap Güvenliği, Paylaşım Yasağı ve Tekrarlı/Yetkisiz Kullanım",
				Body:    "Üyelik hesabı yalnızca kayıtlı kullanıcı veya yetkili klinik personeli tarafından kullanılabilir. Hesap bilgilerinin üçüncü kişilerle paylaşılması, birden fazla hesap açarak kota, limit veya deneme haklarının kötüye kullanılması, Platform çıktılarının veya lisanslı içeriklerinin abonelik kapsamı dışında tekrarlı ve yetkisiz şekilde kullanılması kesinlikle yasaktır.",
			},
			{
				ID:      "legal_remedies",
				Heading: "4. İhlal, Tekrarlı Kullanım ve Hukuki Yollara Başvuru Hakkı",
				Body:    "Kullanıcının işbu sözleşmeye aykırı davrandığının, fikri mülkiyet veya içerik hırsızlığı gerçekleştirdiğinin ya da yetkisiz ve tekrarlı kullanımda bulunduğunun tespit edilmesi halinde; Platform sağlayıcısı önceden bildirimde bulunmaksızın hesabı askıya alma, üyeliği feshetme ve teknik erişimi engelleme hakkına sahiptir. Platform sağlayıcısı ayrıca, haklarını korumak ve uğradığı tüm maddi ve manevi zararları tazmin etmek amacıyla 5846 sayılı Fikir ve Sanat Eserleri Kanunu (FSEK), Türk Borçlar Kanunu (TBK), Türk Ceza Kanunu (TCK) ve ilgili tüm mevzuat kapsamında her türlü hukuki ve cezai yollara başvurma hakkını saklı tutar.",
			},
			{
				ID:      "electronic_consent_evidence",
				Heading: "5. Elektronik Onay ve Delil Sözleşmesi",
				Body:    "Kullanıcının işbu sözleşmeye elektronik ortamda verdiği onay; sözleşme sürüm numarası, metin özet değeri (SHA-256), onay zaman damgası, IP adresi ve tarayıcı bilgisi ile birlikte sistem kayıtlarında güvenli şekilde saklanır. Taraflar, bu elektronik kayıtların 6100 sayılı Hukuk Muhakemeleri Kanunu kapsamında geçerli ve bağlayıcı delil teşkil ettiğini kabul eder.",
			},
		},
	}
}

func termsEN() TermsDocument {
	return TermsDocument{
		Title:   "Treatment Plus Membership and Terms of Use Agreement",
		Summary: "Binding terms governing platform usage, intellectual property protection, prohibition of unauthorized/repeated use, and legal remedies.",
		Sections: []TermsSection{
			{
				ID:      "parties_and_scope",
				Heading: "1. Parties and Scope",
				Body:    "This Membership and Terms of Use Agreement is entered into between the clinic or individual user ('User') registering for or using the Treatment Plus platform ('Platform') and the Platform provider. By creating an account or continuing to use the Platform, the User confirms that they have read, understood, and agreed to all terms herein.",
			},
			{
				ID:      "intellectual_property_anti_theft",
				Heading: "2. Intellectual Property Rights and Prevention of Theft",
				Body:    "All software, UI designs, PDF presentation templates, 3D dental simulations and animations, visual assets, and content provided through the Platform are the exclusive intellectual property of the Platform provider. The User may not copy, reverse-engineer, scrape, reproduce without authorization, reuse in competing or third-party systems, resell, distribute, or present any Platform assets as their own.",
			},
			{
				ID:      "unauthorized_and_repeated_use",
				Heading: "3. Account Security, No Sharing, and Repeated/Unauthorized Use",
				Body:    "Accounts may only be used by the registered User or authorized clinic staff. Sharing account credentials with third parties, creating multiple accounts to bypass quotas, limits, or trial restrictions, or engaging in repeated unauthorized use of Platform outputs or licensed assets outside the active subscription scope is strictly prohibited.",
			},
			{
				ID:      "legal_remedies",
				Heading: "4. Enforcement and Legal Remedies for Violations and Repeated Use",
				Body:    "If any breach, content or IP theft, or repeated unauthorized use is detected, the Platform provider reserves the right to immediately suspend or terminate the account and block technical access without prior notice. Furthermore, the Platform provider expressly reserves the right to pursue all civil and criminal legal remedies to protect its intellectual property rights and recover all material and moral damages arising from such violations.",
			},
			{
				ID:      "electronic_consent_evidence",
				Heading: "5. Electronic Consent and Evidentiary Record",
				Body:    "The User's electronic acceptance of this Agreement is securely recorded together with the agreement version, cryptographic document hash (SHA-256), timestamp, IP address, and user-agent metadata. Both parties agree that these electronic records constitute valid and binding evidence in any dispute.",
			},
		},
	}
}
