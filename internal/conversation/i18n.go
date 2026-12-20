package conversation

import "context"

// Lang is the language of the replies. Telegram stays in Indonesian; the web
// app asks for English (RUPI-507). What people type is understood the same
// way in both: the parser reads Indonesian words and amounts like 15rb.
type Lang string

const (
	LangIndonesian Lang = ""
	LangEnglish    Lang = "en"
)

type langKey struct{}

func withLang(ctx context.Context, l Lang) context.Context {
	return context.WithValue(ctx, langKey{}, l)
}

func english(ctx context.Context) bool {
	l, _ := ctx.Value(langKey{}).(Lang)
	return l == LangEnglish
}

// say picks the Indonesian or the English text.
func say(ctx context.Context, id, en string) string {
	if english(ctx) {
		return en
	}
	return id
}

// CategoryNames are the English names of the parser's categories. The
// Indonesian name stays the stored value and the callback data.
var CategoryNames = map[string]string{
	"Makanan & Minuman": "Food & Drinks",
	"Transportasi":      "Transport",
	"Kos & Utilitas":    "Rent & Utilities",
	"Pulsa & Internet":  "Phone & Internet",
	"Kuliah":            "Education",
	"Belanja":           "Shopping",
	"Hiburan":           "Entertainment",
	"Kesehatan":         "Health",
	"Sosial & Hadiah":   "Social & Gifts",
	"Lainnya":           "Other",
	"Uang Saku":         "Allowance",
	"Gaji/Freelance":    "Salary/Freelance",
	"Beasiswa":          "Scholarship",
}

func categoryName(ctx context.Context, name string) string {
	if en, ok := CategoryNames[name]; ok && english(ctx) {
		return en
	}
	return name
}

// The parser asks its questions in Indonesian; these are the ones it can ask.
// A question written by the LLM is passed on as it is.
var clarifications = map[string]string{
	"Berapa nominalnya?": "How much was it?",
	"Kategori tidak dikenal. Pilih kategori dari tombol Ubah.":                                            "Unknown category. Choose one with the Edit button.",
	"Deskripsi harus 1–200 karakter.":                                                                     "The description must be 1–200 characters.",
	"Tanggalnya kapan? Contoh: kemarin atau tanggal 15.":                                                  "Which date? For example: kemarin (yesterday) or tanggal 15.",
	"Tulis nominal dengan satuan, misalnya 18rb.":                                                         "Write the amount with a unit, for example 18rb or 18k.",
	"Apa yang mau diubah? Nominal, kategori, deskripsi, atau tanggal?":                                    "What should change? The amount, category, description or date?",
	"Transaksi mana yang mau diubah? Belum ketemu di catatan terakhirmu.":                                 "Which transaction? I could not find it in your latest records.",
	`Maaf, Sunrise Cash belum paham. Coba tulis seperti "beli bakso 15rb" atau "bulan ini habis berapa?"`: `Sorry, I didn't get that. Try something like "bakso 15rb", "lunch 20k" or "bulan ini habis berapa?" (how much did I spend this month?).`,
}

func clarification(ctx context.Context, q string) string {
	if en, ok := clarifications[q]; ok && english(ctx) {
		return en
	}
	return q
}

var periodLabels = map[string]string{"Hari ini": "Today", "Minggu ini": "This week", "Bulan ini": "This month"}

func periodLabel(ctx context.Context, label string) string {
	if en, ok := periodLabels[label]; ok && english(ctx) {
		return en
	}
	return label
}
