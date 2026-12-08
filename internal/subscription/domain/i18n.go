package domain

import (
	"fmt"
	"strings"
)

// NormalizeLocale extracts a supported locale ("tr", "en", "ar", "ru") from a
// locale code, BCP-47 tag (e.g. "ru-RU"), or Accept-Language header value.
// Returns "" if no supported locale is present.
func NormalizeLocale(raw string) string {
	for _, part := range strings.Split(raw, ",") {
		tag := strings.TrimSpace(part)
		if idx := strings.IndexByte(tag, ';'); idx >= 0 {
			tag = strings.TrimSpace(tag[:idx])
		}
		if tag == "" {
			continue
		}
		tag = strings.ToLower(tag)
		if idx := strings.IndexAny(tag, "-_"); idx >= 0 {
			tag = tag[:idx]
		}
		switch tag {
		case "tr", "en", "ar", "ru":
			return tag
		}
	}
	return ""
}

// LocalizePlan returns a copy of p with localized Name, Description, and Features
// for the requested locale ("tr", "en", "ar", "ru"). If locale is empty or
// unsupported, p is returned unchanged.
func LocalizePlan(p SubscriptionPlan, locale string) SubscriptionPlan {
	loc := NormalizeLocale(locale)
	if loc == "" {
		return p
	}
	out := p
	quota := p.PlanQuota
	if quota < 0 {
		quota = 0
	}

	switch p.ID {
	case "classic_monthly":
		switch loc {
		case "tr":
			out.Name = "Communication (Aylık)"
			out.Description = fmt.Sprintf("Kurumsal PDF tedavi planları ve 3D simülasyon. Aylık %d kredi.", quota)
			out.Features = []string{
				fmt.Sprintf("Aylık %d+ PDF tedavi planı", quota),
				"Premium PDF Sunumu",
				"Klinik Markası ve Hekim Özgeçmişi",
				"Klinik Bulgular ve Odontogram",
				"Maliyet ve İşlem Tabloları",
				"Aylık ek kredi paketleri",
			}
		case "en":
			out.Name = "Communication (Monthly)"
			out.Description = fmt.Sprintf("Corporate PDF treatment plans and 3D simulation. %d credits per month.", quota)
			out.Features = []string{
				fmt.Sprintf("%d+ PDFs per month", quota),
				"Premium PDF Presentation",
				"Clinic Brand & Doctor Bio",
				"Clinical Findings & Odontogram",
				"Cost & Procedure Tables",
				"Extra PDF packs available monthly",
			}
		case "ru":
			out.Name = "Communication (Ежемесячно)"
			out.Description = fmt.Sprintf("Корпоративные PDF-планы лечения и 3D-симуляция. %d кредитов в месяц.", quota)
			out.Features = []string{
				fmt.Sprintf("%d+ PDF-планов в месяц", quota),
				"Премиальная PDF-презентация",
				"Брендинг клиники и профиль врача",
				"Клинические данные и одонтограмма",
				"Таблицы процедур и стоимости",
				"Доступны дополнительные пакеты кредитов",
			}
		case "ar":
			out.Name = "Communication (شهري)"
			out.Description = fmt.Sprintf("خطط علاج PDF احترافية ومحاكاة ثلاثية الأبعاد. %d رصيد شهرياً.", quota)
			out.Features = []string{
				fmt.Sprintf("%d+ خطة PDF شهرياً", quota),
				"عرض PDF احترافي",
				"هوية العيادة والسيرة الذاتية للطبيب",
				"النتائج السريرية ومخطط الأسنان",
				"جداول الإجراءات والتكاليف",
				"باقات رصيد إضافية متاحة شهرياً",
			}
		}

	case "classic_yearly":
		switch loc {
		case "tr":
			out.Name = "Communication (Yıllık)"
			out.Description = fmt.Sprintf("Kurumsal PDF tedavi planları ve 3D simülasyon. Aylık %d kredi.", quota)
			out.Features = []string{
				fmt.Sprintf("Aylık %d+ PDF tedavi planı", quota),
				"Premium PDF Sunumu",
				"Klinik Markası ve Hekim Özgeçmişi",
				"Klinik Bulgular ve Odontogram",
				"Maliyet ve İşlem Tabloları",
				"Aylık ek kredi paketleri",
			}
		case "en":
			out.Name = "Communication (Yearly)"
			out.Description = fmt.Sprintf("Corporate PDF treatment plans and 3D simulation. %d credits per month.", quota)
			out.Features = []string{
				fmt.Sprintf("%d+ PDFs per month", quota),
				"Premium PDF Presentation",
				"Clinic Brand & Doctor Bio",
				"Clinical Findings & Odontogram",
				"Cost & Procedure Tables",
				"Extra PDF packs available monthly",
			}
		case "ru":
			out.Name = "Communication (Ежегодно)"
			out.Description = fmt.Sprintf("Корпоративные PDF-планы лечения и 3D-симуляция. %d кредитов в месяц.", quota)
			out.Features = []string{
				fmt.Sprintf("%d+ PDF-планов в месяц", quota),
				"Премиальная PDF-презентация",
				"Брендинг клиники и профиль врача",
				"Клинические данные и одонтограмма",
				"Таблицы процедур и стоимости",
				"Доступны дополнительные пакеты кредитов",
			}
		case "ar":
			out.Name = "Communication (سنوي)"
			out.Description = fmt.Sprintf("خطط علاج PDF احترافية ومحاكاة ثلاثية الأبعاد. %d رصيد شهرياً.", quota)
			out.Features = []string{
				fmt.Sprintf("%d+ خطة PDF شهرياً", quota),
				"عرض PDF احترافي",
				"هوية العيادة والسيرة الذاتية للطبيب",
				"النتائج السريرية ومخطط الأسنان",
				"جداول الإجراءات والتكاليف",
				"باقات رصيد إضافية متاحة شهرياً",
			}
		}

	case "ultimate_monthly":
		switch loc {
		case "tr":
			out.Name = "Professional (Aylık)"
			out.Description = fmt.Sprintf("Kurumsal PDF, 3D simülasyon ve interaktif web sunumu. Aylık %d kredi.", quota)
			out.Features = []string{
				fmt.Sprintf("Aylık %d+ PDF tedavi planı", quota),
				"Communication paketindeki her şey",
				"İnteraktif Mobil Web Deneyimi (/p/{token})",
				"3D Dental Simülasyon Klipleri",
				"Kişiselleştirilmiş Video ve Karşılama Mektubu",
				"Öncesi ve Sonrası İnteraktif Karşılaştırma",
				"Gerçek Zamanlı Hasta Etkileşim Takibi",
				"Tek Tıkla Dijital Onay ve İmza",
				"Doğrudan WhatsApp ve Arama Merkezi",
				"Aylık ek kredi paketleri",
			}
		case "en":
			out.Name = "Professional (Monthly)"
			out.Description = fmt.Sprintf("Corporate PDF, 3D simulation, and interactive web presentation. %d credits per month.", quota)
			out.Features = []string{
				fmt.Sprintf("%d+ PDFs per month", quota),
				"Everything in Communication",
				"Interactive Mobile Web Experience (/p/{token})",
				"3D Dental Simulation Clips",
				"Personalized Video & Welcome Letter",
				"Before & After Interactive Slider",
				"Real-Time Patient Engagement Telemetry",
				"One-Click Digital Acceptance & Signature",
				"Direct WhatsApp & Call Hub",
				"Extra PDF packs available monthly",
			}
		case "ru":
			out.Name = "Professional (Ежемесячно)"
			out.Description = fmt.Sprintf("Корпоративный PDF, 3D-симуляция и интерактивная веб-презентация. %d кредитов в месяц.", quota)
			out.Features = []string{
				fmt.Sprintf("%d+ PDF-планов в месяц", quota),
				"Всё из тарифа Communication",
				"Интерактивный мобильный веб-портал (/p/{token})",
				"3D-клипы стоматологической симуляции",
				"Персональное видео и приветственное письмо",
				"Интерактивный слайдер «До и После»",
				"Аналитика просмотров пациента в реальном времени",
				"Цифровое подтверждение и подпись в один клик",
				"Прямая связь через WhatsApp и звонок",
				"Доступны дополнительные пакеты кредитов",
			}
		case "ar":
			out.Name = "Professional (شهري)"
			out.Description = fmt.Sprintf("ملفات PDF احترافية ومحاكاة ثلاثية الأبعاد وعرض ويب تفاعلي. %d رصيد شهرياً.", quota)
			out.Features = []string{
				fmt.Sprintf("%d+ خطة PDF شهرياً", quota),
				"كل مزايا باقة Communication",
				"تجربة ويب تفاعلية للجوال (/p/{token})",
				"مقاطع محاكاة أسنان ثلاثية الأبعاد",
				"فيديو مخصص ورسالة ترحيب",
				"مقارنة تفاعلية قبل وبعد العلاج",
				"تحليلات تفاعل المريض في الوقت الفعلي",
				"موافقة وتوقيع رقمي بنقرة واحدة",
				"تواصل مباشر عبر واتساب والمكالمات",
				"باقات رصيد إضافية متاحة شهرياً",
			}
		}

	case "ultimate_yearly":
		switch loc {
		case "tr":
			out.Name = "Professional (Yıllık)"
			out.Description = fmt.Sprintf("Kurumsal PDF, 3D simülasyon ve interaktif web sunumu. Aylık %d kredi.", quota)
			out.Features = []string{
				"Professional Aylık paketindeki her şey",
				"2 Ay Ücretsiz",
				fmt.Sprintf("Aylık %d+ PDF tedavi planı", quota),
				"2 Saatlik Birebir Kurulum ve Eğitim Oturumu",
				"Özel Şablon ve Fiyat Listesi Kurulumu",
				"VIP Destek",
				"Aylık ek kredi paketleri",
			}
		case "en":
			out.Name = "Professional (Yearly)"
			out.Description = fmt.Sprintf("Corporate PDF, 3D simulation, and interactive web presentation. %d credits per month.", quota)
			out.Features = []string{
				"Everything in Professional Monthly",
				"2 Months Free",
				fmt.Sprintf("%d+ PDFs per month", quota),
				"2-Hour Dedicated 1-on-1 Onboarding Session",
				"Custom Template & Pricing List Setup",
				"VIP Support",
				"Extra PDF packs available monthly",
			}
		case "ru":
			out.Name = "Professional (Ежегодно)"
			out.Description = fmt.Sprintf("Корпоративный PDF, 3D-симуляция и интерактивная веб-презентация. %d кредитов в месяц.", quota)
			out.Features = []string{
				"Всё из тарифа Professional (Ежемесячно)",
				"2 месяца бесплатно",
				fmt.Sprintf("%d+ PDF-планов в месяц", quota),
				"2-часовая индивидуальная сессия внедрения",
				"Настройка шаблонов и прайс-листа под клинику",
				"VIP-поддержка",
				"Доступны дополнительные пакеты кредитов",
			}
		case "ar":
			out.Name = "Professional (سنوي)"
			out.Description = fmt.Sprintf("ملفات PDF احترافية ومحاكاة ثلاثية الأبعاد وعرض ويب تفاعلي. %d رصيد شهرياً.", quota)
			out.Features = []string{
				"كل مزايا باقة Professional الشهرية",
				"شهران مجاناً",
				fmt.Sprintf("%d+ خطة PDF شهرياً", quota),
				"جلسة تدريب وإعداد فردية لمدة ساعتين",
				"إعداد القوالب وقائمة الأسعار الخاصة بالعيادة",
				"دعم VIP",
				"باقات رصيد إضافية متاحة شهرياً",
			}
		}

	case PlanIDFreeTrial:
		switch loc {
		case "tr":
			out.Name = "Ücretsiz Deneme"
			out.Description = fmt.Sprintf("%d ücretsiz tedavi planı hakkı ile Treatment+ deneyimini keşfedin.", quota)
			out.Features = []string{
				fmt.Sprintf("%d Ücretsiz Tedavi Planı Hakkı", quota),
				"Kurumsal PDF Kitapçığı",
				"İnteraktif Web Sunumu için Professional Pakete Yükseltin",
			}
		case "en":
			out.Name = "Free Trial"
			out.Description = fmt.Sprintf("Explore Treatment+ with %d complimentary treatment plan credits.", quota)
			out.Features = []string{
				fmt.Sprintf("%d Free Treatment Plan Credits", quota),
				"Corporate PDF Booklet",
				"Upgrade to Professional for Interactive Web Presentations",
			}
		case "ru":
			out.Name = "Бесплатный пробный период"
			out.Description = fmt.Sprintf("Попробуйте Treatment+ с %d бесплатными кредитами на планы лечения.", quota)
			out.Features = []string{
				fmt.Sprintf("%d бесплатных планов лечения", quota),
				"Корпоративный PDF-буклет",
				"Перейдите на Professional для интерактивных веб-презентаций",
			}
		case "ar":
			out.Name = "تجربة مجانية"
			out.Description = fmt.Sprintf("جرّب Treatment+ مع %d خطط علاج مجانية.", quota)
			out.Features = []string{
				fmt.Sprintf("%d خطط علاج مجانية", quota),
				"كتيب PDF احترافي",
				"قم بالترقية إلى Professional للعروض التفاعلية على الويب",
			}
		}

	case PlanIDFreeZero:
		switch loc {
		case "tr":
			out.Name = "Aktif Paket Yok"
			out.Description = "Yeni tedavi planı oluşturmak için bir abonelik paketi seçin."
		case "en":
			out.Name = "No Active Plan"
			out.Description = "Choose a subscription plan to create new treatment plans."
		case "ru":
			out.Name = "Нет активного тарифа"
			out.Description = "Выберите тариф подписки для создания новых планов лечения."
		case "ar":
			out.Name = "لا توجد باقة نشطة"
			out.Description = "اختر باقة اشتراك لإنشاء خطط علاج جديدة."
		}
	}

	return out
}

// LocalizeAddonPack returns a copy of p with localized Label and Description
// for the requested locale ("tr", "en", "ar", "ru").
func LocalizeAddonPack(p CreditAddonPack, locale string) CreditAddonPack {
	loc := NormalizeLocale(locale)
	if loc == "" {
		return p
	}
	out := p
	switch loc {
	case "tr":
		out.Label = fmt.Sprintf("+%d Ek Kredi", p.Credits)
		switch p.ID {
		case "addon_10":
			out.Description = "Yoğun haftalar için hızlı tek seferlik kredi takviyesi."
		case "addon_30":
			out.Description = "Aylık artışlar için en çok tercih edilen ek kredi paketi."
		case "addon_60":
			out.Description = "Yüksek hacimli dönemler için en avantajlı birim maliyet."
		}
	case "en":
		out.Label = fmt.Sprintf("+%d Extra Credits", p.Credits)
		switch p.ID {
		case "addon_10":
			out.Description = "Quick one-time credit top-up for busy weeks."
		case "addon_30":
			out.Description = "Most popular credit pack for monthly demand spikes."
		case "addon_60":
			out.Description = "Best unit value for high-volume periods."
		}
	case "ru":
		out.Label = fmt.Sprintf("+%d доп. кредитов", p.Credits)
		switch p.ID {
		case "addon_10":
			out.Description = "Быстрое разовое пополнение кредитов для загруженных недель."
		case "addon_30":
			out.Description = "Самый популярный пакет кредитов при росте месячного потока."
		case "addon_60":
			out.Description = "Самая выгодная стоимость за кредит для периодов высокой нагрузки."
		}
	case "ar":
		out.Label = fmt.Sprintf("+%d رصيد إضافي", p.Credits)
		switch p.ID {
		case "addon_10":
			out.Description = "تعبئة رصيد سريعة لمرة واحدة للأسابيع المزدحمة."
		case "addon_30":
			out.Description = "باقة الرصيد الأكثر طلباً لفترات الزيادة الشهرية."
		case "addon_60":
			out.Description = "أفضل تكلفة للوحدة في فترات العمل الكثيف."
		}
	}
	return out
}
