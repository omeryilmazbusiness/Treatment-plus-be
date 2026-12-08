package http

import "strings"

type shareCopy struct {
	Lang               string
	Dir                string
	TitleSuffix        string
	HeroBadge          string
	PreparedBy         string
	DateLabel          string
	TotalAmountLabel   string
	WelcomeHeading     string
	StagesHeading      string
	StagesSubtitle     string
	VisitCountFmt      string
	EmptyVisits        string
	DefaultPhaseFmt    string
	ToothBadgeFmt      string
	QuantityFmt        string
	DoctorHeading      string
	ReadyHeading       string
	ReadySubtitle      string
	DownloadPDFLabel   string
	TotalInvestmentLbl string
	AcceptedBtn        string
	AcceptBtn          string
	AlreadyAcceptedMsg string
	SignaturePrompt    string
	AcceptSuccessMsg   string
	AcceptErrorMsg     string
	NetworkErrorMsg    string
}

func resolveShareLocale(planLocale, clinicLocale string) string {
	for _, raw := range []string{planLocale, clinicLocale} {
		loc := strings.ToLower(strings.TrimSpace(raw))
		switch loc {
		case "tr", "en", "ar", "ru":
			return loc
		}
	}
	return "tr"
}

func shareCopyFor(locale string) shareCopy {
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "en":
		return shareCopy{
			Lang:               "en",
			Dir:                "ltr",
			TitleSuffix:        "Treatment Plan",
			HeroBadge:          "Personalized Treatment Experience",
			PreparedBy:         "Prepared by:",
			DateLabel:          "Date",
			TotalAmountLabel:   "Total Amount",
			WelcomeHeading:     "Message from Our Clinic",
			StagesHeading:      "Treatment Stages",
			StagesSubtitle:     "Step-by-step planned visits and procedures",
			VisitCountFmt:      "%d Visits",
			EmptyVisits:        "No treatment items have been added yet.",
			DefaultPhaseFmt:    "Visit %d",
			ToothBadgeFmt:      "Tooth %s",
			QuantityFmt:        "%d Qty",
			DoctorHeading:      "Your Clinician",
			ReadyHeading:       "Ready for Your New Smile?",
			ReadySubtitle:      "You can digitally approve your treatment plan now or contact our clinician via WhatsApp.",
			DownloadPDFLabel:   "Download Classic PDF Version",
			TotalInvestmentLbl: "Total Investment",
			AcceptedBtn:        "✓ Treatment Plan Approved",
			AcceptBtn:          "Approve Treatment Plan",
			AlreadyAcceptedMsg: "This plan has already been approved.",
			SignaturePrompt:    "Please enter your full name to approve the plan:",
			AcceptSuccessMsg:   "Your treatment plan has been approved! Our clinic will contact you shortly.",
			AcceptErrorMsg:     "An error occurred, please try again.",
			NetworkErrorMsg:    "Connection error.",
		}
	case "ru":
		return shareCopy{
			Lang:               "ru",
			Dir:                "ltr",
			TitleSuffix:        "План лечения",
			HeroBadge:          "Персональный план лечения",
			PreparedBy:         "Подготовил(а):",
			DateLabel:          "Дата",
			TotalAmountLabel:   "Итоговая сумма",
			WelcomeHeading:     "Сообщение от клиники",
			StagesHeading:      "Этапы лечения",
			StagesSubtitle:     "Пошаговый график визитов и процедур",
			VisitCountFmt:      "%d визит(ов)",
			EmptyVisits:        "Процедуры ещё не добавлены.",
			DefaultPhaseFmt:    "Визит %d",
			ToothBadgeFmt:      "Зуб %s",
			QuantityFmt:        "%d шт.",
			DoctorHeading:      "Ваш врач",
			ReadyHeading:       "Готовы к новой улыбке?",
			ReadySubtitle:      "Вы можете подтвердить план лечения онлайн прямо сейчас или связаться с врачом в WhatsApp.",
			DownloadPDFLabel:   "Скачать PDF-версию",
			TotalInvestmentLbl: "Итоговая стоимость",
			AcceptedBtn:        "✓ План лечения подтверждён",
			AcceptBtn:          "Подтвердить план лечения",
			AlreadyAcceptedMsg: "Этот план уже был подтверждён ранее.",
			SignaturePrompt:    "Пожалуйста, введите ваше имя и фамилию для подтверждения плана:",
			AcceptSuccessMsg:   "Ваш план лечения успешно подтверждён! Клиника свяжется с вами в ближайшее время.",
			AcceptErrorMsg:     "Произошла ошибка, пожалуйста, попробуйте ещё раз.",
			NetworkErrorMsg:    "Ошибка подключения.",
		}
	case "ar":
		return shareCopy{
			Lang:               "ar",
			Dir:                "rtl",
			TitleSuffix:        "خطة العلاج",
			HeroBadge:          "تجربة علاج مخصصة",
			PreparedBy:         "إعداد:",
			DateLabel:          "التاريخ",
			TotalAmountLabel:   "المبلغ الإجمالي",
			WelcomeHeading:     "رسالة من عيادتنا",
			StagesHeading:      "مراحل العلاج",
			StagesSubtitle:     "الزيارات والإجراءات المخططة خطوة بخطوة",
			VisitCountFmt:      "%d جلسات",
			EmptyVisits:        "لم تتم إضافة بنود علاجية بعد.",
			DefaultPhaseFmt:    "الجلسة %d",
			ToothBadgeFmt:      "السن %s",
			QuantityFmt:        "%d عدد",
			DoctorHeading:      "طبيبك المعالج",
			ReadyHeading:       "هل أنت مستعد لابتسامتك الجديدة؟",
			ReadySubtitle:      "يمكنك الموافقة على خطة العلاج رقمياً الآن أو التواصل مع طبيبنا عبر واتساب.",
			DownloadPDFLabel:   "تحميل نسخة PDF",
			TotalInvestmentLbl: "إجمالي التكلفة",
			AcceptedBtn:        "✓ تمت الموافقة على خطة العلاج",
			AcceptBtn:          "الموافقة على خطة العلاج",
			AlreadyAcceptedMsg: "تمت الموافقة على هذه الخطة مسبقاً.",
			SignaturePrompt:    "يرجى إدخال اسمك الكامل للموافقة على الخطة:",
			AcceptSuccessMsg:   "تمت الموافقة على خطة العلاج بنجاح! ستتواصل معك العيادة قريباً.",
			AcceptErrorMsg:     "حدث خطأ، يرجى المحاولة مرة أخرى.",
			NetworkErrorMsg:    "خطأ في الاتصال.",
		}
	default:
		return shareCopy{
			Lang:               "tr",
			Dir:                "ltr",
			TitleSuffix:        "Tedavi Planı",
			HeroBadge:          "Kişiselleştirilmiş Tedavi Deneyimi",
			PreparedBy:         "Hazırlayan:",
			DateLabel:          "Tarih",
			TotalAmountLabel:   "Toplam Tutar",
			WelcomeHeading:     "Kliniğimizden Mesaj",
			StagesHeading:      "Tedavi Aşamaları",
			StagesSubtitle:     "Adım adım planlanan seanslar ve işlemler",
			VisitCountFmt:      "%d Seans",
			EmptyVisits:        "Henüz tedavi kalemi eklenmemiş.",
			DefaultPhaseFmt:    "%d. Seans",
			ToothBadgeFmt:      "Diş %s",
			QuantityFmt:        "%d Adet",
			DoctorHeading:      "Hekiminiz",
			ReadyHeading:       "Yeni Gülüşünüz İçin Hazır mısınız?",
			ReadySubtitle:      "Tedavi planınızı hemen dijital olarak onaylayabilir veya hekimimizle WhatsApp üzerinden iletişime geçebilirsiniz.",
			DownloadPDFLabel:   "Klasik PDF Versiyonunu İndir",
			TotalInvestmentLbl: "Toplam Yatırım",
			AcceptedBtn:        "✓ Tedavi Planı Onaylandı",
			AcceptBtn:          "Tedavi Planını Onayla",
			AlreadyAcceptedMsg: "Bu plan zaten daha önce onaylanmıştır.",
			SignaturePrompt:    "Lütfen planı onaylamak için Adınızı ve Soyadınızı giriniz:",
			AcceptSuccessMsg:   "Tedavi planınız başarıyla onaylandı! Kliniğimiz en kısa sürede sizinle iletişime geçecektir.",
			AcceptErrorMsg:     "Bir hata oluştu, lütfen tekrar deneyiniz.",
			NetworkErrorMsg:    "Bağlantı hatası.",
		}
	}
}
