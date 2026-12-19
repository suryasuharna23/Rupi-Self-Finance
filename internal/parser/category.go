package parser

import (
	"regexp"
	"strings"
)

const (
	CatFood          = "Makanan & Minuman"
	CatTransport     = "Transportasi"
	CatKos           = "Kos & Utilitas"
	CatPhone         = "Pulsa & Internet"
	CatKuliah        = "Kuliah"
	CatShopping      = "Belanja"
	CatEntertainment = "Hiburan"
	CatHealth        = "Kesehatan"
	CatSocial        = "Sosial & Hadiah"
	CatOther         = "Lainnya"

	CatAllowance   = "Uang Saku"
	CatSalary      = "Gaji/Freelance"
	CatScholarship = "Beasiswa"
)

var ExpenseCategories = []string{
	CatFood, CatTransport, CatKos, CatPhone, CatKuliah, CatShopping,
	CatEntertainment, CatHealth, CatSocial, CatOther,
}

var IncomeCategories = []string{CatAllowance, CatSalary, CatScholarship, CatOther}

var expenseKeywords = map[string][]string{
	CatFood: {"makan", "bakso", "nasi", "mie", "mi", "ayam", "soto", "sate", "es teh", "teh", "kopi",
		"kopken", "minum", "jajan", "snack", "gorengan", "martabak", "seblak", "galon", "warteg",
		"sarapan", "boba", "roti", "indomie", "geprek", "pecel", "bubur", "mkn", "ngopi", "nasgor", "baso"},
	CatTransport: {"bensin", "ojek", "ojol", "gojek", "grab", "maxim", "parkir", "bus", "krl",
		"kereta", "angkot", "transjakarta", "tol", "taksi", "pertalite", "pertamax"},
	CatKos:   {"kos", "kost", "listrik", "token", "air", "wifi", "laundry", "sewa"},
	CatPhone: {"pulsa", "kuota", "paket data", "internet"},
	CatKuliah: {"print", "fotokopi", "fotocopy", "buku", "ukt", "spp", "modul", "praktikum", "jilid", "tugas",
		"pulpen", "kertas", "skripsi", "sidang"},
	CatShopping: {"baju", "sepatu", "celana", "shopee", "tokopedia", "sabun", "sampo", "skincare", "belanja", "indomaret", "alfamart",
		"jaket", "sandal", "kaos", "kemeja", "tas", "hp"},
	CatEntertainment: {"nonton", "bioskop", "netflix", "spotify", "game", "topup", "top up", "karaoke", "konser", "youtube"},
	CatHealth:        {"obat", "dokter", "apotek", "vitamin", "klinik", "masker"},
	CatSocial:        {"kado", "hadiah", "sumbangan", "infaq", "sedekah", "traktir", "kondangan", "patungan", "zakat"},
}

var incomeKeywords = map[string][]string{
	CatAllowance:   {"ortu", "mama", "papa", "ibu", "ayah", "bapak", "uang saku", "kiriman", "kasih"},
	CatSalary:      {"gaji", "gajian", "freelance", "fee", "honor", "proyek", "project", "honor"},
	CatScholarship: {"beasiswa", "kip"},
}

// incomeWords mark a message as income.
var incomeWords = []string{"dapet", "dapat", "gajian", "transferan", "dikasih", "cair", "beasiswa", "terima", "masuk", "kiriman", "honor"}

// familyGaveRe catches "ortu kasih 500rb" or "mama transfer 1jt". A bare
// "kasih" is not an income word because "kasih tip ojol 5rb" is an expense.
var familyGaveRe = regexp.MustCompile(`(?i)\b(ortu|mama|papa|ibu|ayah|bapak)\s+(kasih|kirim|transfer)\b`)

func IsIncome(text string) bool {
	return containsAny(text, incomeWords) || familyGaveRe.MatchString(text)
}

// Categorize returns a default category and whether a keyword was recognised.
func Categorize(text string, t TransactionType) (string, bool) {
	// Social goes first: "traktir temen makan" is a gift, not food.
	keywords, order := expenseKeywords, append([]string{CatSocial}, ExpenseCategories...)
	if t == TypeIncome {
		keywords, order = incomeKeywords, IncomeCategories
	}
	for _, cat := range order {
		if containsAny(text, keywords[cat]) {
			return cat, true
		}
	}
	return CatOther, false
}

// containsAny matches whole words (or phrases), case-insensitively.
func containsAny(text string, words []string) bool {
	padded := " " + strings.Join(strings.FieldsFunc(strings.ToLower(text), isSeparator), " ") + " "
	for _, w := range words {
		if strings.Contains(padded, " "+w+" ") {
			return true
		}
	}
	return false
}

func isSeparator(r rune) bool {
	return r == ' ' || r == ',' || r == '.' || r == '?' || r == '!' || r == '\n' || r == '\t'
}
