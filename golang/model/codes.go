package model

// PaymentType is how a document is paid (UJP10-01/-02): a code and its description from the gateway's code list
// ("Шифрарник за начин на плаќање", 24.04.2026). The list is served by the gateway, so any pair is accepted; the
// known ones are variables. The zero PaymentType is none.
type PaymentType struct {
	code, description string
}

var (
	P10 = PaymentType{"P10", "Плаќање во готово"}
	P11 = PaymentType{"P11", "Плаќање со картичка"}
	P12 = PaymentType{"P12", "Плаќање преку банка"}
	P13 = PaymentType{"P13", "Плаќање на рати"}
	P14 = PaymentType{"P14", "Онлајн банкарско плаќање"}
	P15 = PaymentType{"P15", "Плаќање преку мобилна апликација"}
	P16 = PaymentType{"P16", "Давање без надомест"}
	P17 = PaymentType{"P17", "Компензација"}
	P18 = PaymentType{"P18", "Плаќање со вредносен ваучер"}
	P19 = PaymentType{"P19", "Други платежни инструменти"}
)

// NewPaymentType checks and returns the pair.
func NewPaymentType(code, description string) (PaymentType, error) {
	var c check
	c.required(code, "UJP10-01", "paymentType.code", 3)
	c.required(description, "UJP10-02", "paymentType.description", 40)
	if c.err != nil {
		return PaymentType{}, c.err
	}
	return PaymentType{code, description}, nil
}

func (p PaymentType) Code() string        { return p.code }
func (p PaymentType) Description() string { return p.description }

// IsZero reports whether p is the zero PaymentType, which stands for none stated.
func (p PaymentType) IsZero() bool { return p == PaymentType{} }

// VoidReason is why a document is stornoed: a code and its name from the gateway's code list ("Причини за
// сторнирање", sifrarnici of 24.04.2026). The list is served by the gateway, so any pair is accepted; the known
// ones are variables. The zero VoidReason is none.
type VoidReason struct {
	code, name string
}

var (
	S1 = VoidReason{"S-1", "Погрешен купувач"}
	S2 = VoidReason{"S-2", "Поништување на договор"}
	S3 = VoidReason{"S-3", "Стоката е вратена во целост"}
	S4 = VoidReason{"S-4", "Двојно фактурирање на ист промет"}
	// S5 is "Друго": the code list asks for free text, so the storno's comment is required.
	S5 = VoidReason{"S-5", "Друго"}
)

// NewVoidReason checks and returns the pair.
func NewVoidReason(code, name string) (VoidReason, error) {
	var c check
	c.required(code, "voidReason", "code", 10)
	c.required(name, "voidReason", "name", 200)
	if c.err != nil {
		return VoidReason{}, c.err
	}
	return VoidReason{code, name}, nil
}

func (r VoidReason) Code() string { return r.code }
func (r VoidReason) Name() string { return r.name }

// IsZero reports whether r is the zero VoidReason.
func (r VoidReason) IsZero() bool { return r == VoidReason{} }

// needsComment is S5's free text.
//
// ProvisionalSpec: the code list says 'Друго (внес на слободен текст)'; that the comment is therefore mandatory
// is the library's reading.
func (r VoidReason) needsComment() bool { return r == S5 }

// CorrectionReason is why a document corrects another: a code and its name from the gateway's code list
// ("Причини за исправка", sifrarnici of 24.04.2026). The list is served by the gateway, so any pair is accepted;
// the known ones are variables. The zero CorrectionReason is none.
type CorrectionReason struct {
	code, name string
}

var (
	C01 = CorrectionReason{"C01", "Грешка во цена"}
	C02 = CorrectionReason{"C02", "Грешка во количина"}
	C03 = CorrectionReason{"C03", "Делумно враќање на стока"}
	C04 = CorrectionReason{"C04", "Погрешен даночен индикатор"}
	C05 = CorrectionReason{"C05", "Погрешна ДДВ стапка"}
	C06 = CorrectionReason{"C06", "Погрешна даночна основица"}
	C07 = CorrectionReason{"C07", "Исправка на опис"}
	// C08 is "Друго": the code list asks for free text, so the correction's comment is required.
	C08 = CorrectionReason{"C08", "Друго"}
)

// NewCorrectionReason checks and returns the pair.
func NewCorrectionReason(code, name string) (CorrectionReason, error) {
	var c check
	c.required(code, "correctionReason", "code", 10)
	c.required(name, "correctionReason", "name", 200)
	if c.err != nil {
		return CorrectionReason{}, c.err
	}
	return CorrectionReason{code, name}, nil
}

func (r CorrectionReason) Code() string { return r.code }
func (r CorrectionReason) Name() string { return r.name }

// IsZero reports whether r is the zero CorrectionReason.
func (r CorrectionReason) IsZero() bool { return r == CorrectionReason{} }

// needsComment is C08's free text.
//
// ProvisionalSpec: the code list says 'Друго (внес на слободен текст)'; that the comment is therefore mandatory
// is the library's reading.
func (r CorrectionReason) needsComment() bool { return r == C08 }

// RefDocumentType is the type of a referenced document (UJP02-01-01/-02): a code and its name from the gateway's
// code list, as of its 16.10.2026 revision. The list is served by the gateway and grows, so any pair is accepted;
// the known ones are variables, with the eleven added on 15.10 last. ST and KR are the references a storno and a
// correction make to the document they void or replace: one type for both until 22.10.2026, when the changelog
// split it into ST Сторно and KR Корекција, each of which must carry a valid EUID. The 2026-04-24 code list
// predates both. The zero RefDocumentType is none.
type RefDocumentType struct {
	code, name string
}

var (
	RefDOG     = RefDocumentType{"DOG", "Договор"}
	RefJN      = RefDocumentType{"JN", "Документ за јавна набавка"}
	RefC_D     = RefDocumentType{"C_D", "Царинска декларација"}
	RefC_R     = RefDocumentType{"C_R", "Решение од Царинска управа"}
	RefGRD     = RefDocumentType{"GRD", "Градежни документи"}
	RefTRN     = RefDocumentType{"TRN", "Транспортни документи"}
	RefPRO     = RefDocumentType{"PRO", "Профактура"}
	RefKUP     = RefDocumentType{"KUP", "Референца на купувач"}
	RefNAR     = RefDocumentType{"NAR", "Нарачка"}
	RefPON     = RefDocumentType{"PON", "Понуда"}
	RefFIS     = RefDocumentType{"FIS", "Фискална сметка"}
	RefDOC     = RefDocumentType{"DOC", "Други документи"}
	RefST      = RefDocumentType{"ST", "Сторно"}
	RefKR      = RefDocumentType{"KR", "Корекција"}
	RefPRJ     = RefDocumentType{"PRJ", "Проект"}
	RefREZ     = RefDocumentType{"REZ", "Документ за проценка за цели на инвестициско вложување во објект на закуподавач"}
	RefDOC_SEP = RefDocumentType{"DOC_SEP", "Документ за СЕП проект"}
	RefIDU     = RefDocumentType{"IDU", "Испорака на доброто/услугата"}
	RefSYS     = RefDocumentType{"SYS", "Од систем"}
	RefPRE     = RefDocumentType{"PRE", "Пресметка од странско лице"}
	RefRMP     = RefDocumentType{"RMP", "Решение од Министерство за Правда"}
	RefZPPUJN  = RefDocumentType{"ZPPUJN", "Записник за продажба на предмети со усно јавно надавање"}
	RefPPPNS   = RefDocumentType{"PPPNS", "Договор за продажба на подвижни предмети со непосредна спогодба"}
	RefZNED    = RefDocumentType{"ZNED", "Заклучок за намирување на еден доверител"}
	RefZNPD    = RefDocumentType{"ZNPD", "Заклучок за намирување на повеќе доверители"}
	RefPPPV    = RefDocumentType{"PPPV", "Потврда за предавање на подвижни предмети во владение"}
	RefZPNUJN  = RefDocumentType{"ZPNUJN", "Засписник за продажба на недвижност со усно јавно наддавање"}
	RefPNNS    = RefDocumentType{"PNNS", "Договор за продажба на недвижност со непосредна спогодба"}
	RefDPPN    = RefDocumentType{"DPPN", "Записник за делба на износот простигнат со продажба на недвижност"}
	RefRPNKV   = RefDocumentType{"RPNKV", "Решение за предавање на надвижноста на купувачот во владение"}
	RefPIP     = RefDocumentType{"PIP", "Потврда за извршена продажба"}
)

// NewRefDocumentType checks and returns the pair.
func NewRefDocumentType(code, name string) (RefDocumentType, error) {
	var c check
	c.required(code, "UJP02-01-01", "referenceType.code", 20)
	c.required(name, "UJP02-01-02", "referenceType.name", 80)
	if c.err != nil {
		return RefDocumentType{}, c.err
	}
	return RefDocumentType{code, name}, nil
}

func (t RefDocumentType) Code() string { return t.code }
func (t RefDocumentType) Name() string { return t.name }

// IsZero reports whether t is the zero RefDocumentType.
func (t RefDocumentType) IsZero() bool { return t == RefDocumentType{} }

// NamesAnOriginal is true for ST and KR, whose number must be the EUID of the original (changelog 22.10.2026).
func (t RefDocumentType) NamesAnOriginal() bool {
	return t.code == RefST.code || t.code == RefKR.code
}

// DocIndicator is the additional indicator of a document (UJP01-15) and the kinds each value is valid on, from
// the 14.09.2026 changelog. The final invoice that closes an advance and a commission sale are valid on a 100;
// the others belong to kinds this library does not ship (200, 210, 660), so they are valid on none of its kinds.
// No indicator, the zero DocIndicator, is the common case.
type DocIndicator int

const (
	// Konecna is a final invoice that closes an advance.
	Konecna DocIndicator = iota + 1
	// Komisiona is a commission sale (also valid on a 900 dispatch note).
	Komisiona
	// PN is forced collection (200 and 210).
	PN
	// PI is forced execution (200 and 210).
	PI
	// TUR is a tour operator (660).
	TUR
	// DOBRA is second-hand goods (660).
	DOBRA
)

// String is the indicator's name as UJP writes it, e.g. KONECNA.
func (i DocIndicator) String() string {
	switch i {
	case Konecna:
		return "KONECNA"
	case Komisiona:
		return "KOMISIONA"
	case PN:
		return "PN"
	case PI:
		return "PI"
	case TUR:
		return "TUR"
	case DOBRA:
		return "DOBRA"
	}
	return "null"
}

// ValidOn reports whether the indicator is valid on kind.
func (i DocIndicator) ValidOn(kind DocumentKind) bool {
	return (i == Konecna || i == Komisiona) && kind == Invoice
}
