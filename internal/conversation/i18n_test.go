package conversation

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/suryasuharna23/rupi/internal/parser"
)

func (h *harness) sendEnglish(text string) []Reply {
	h.t.Helper()
	in := h.incoming(text)
	in.Lang = LangEnglish
	return h.handle(in)
}

func (h *harness) tapEnglish(data string) []Reply {
	h.t.Helper()
	in := h.incoming("")
	in.CallbackData, in.Lang = data, LangEnglish
	return h.handle(in)
}

func TestEnglishRepliesForTheWeb(t *testing.T) {
	h := newHarness(t)
	h.parser.result = expenseResult(15000, "bakso", parser.CatFood, 1)
	got := h.sendEnglish("bakso 15rb")
	assertContains(t, got, "Recorded:\n• Expense bakso — Rp15.000 (Food & Drinks)")
	if b := got[0].Buttons[0]; b[0].Text != "Edit" || b[1].Text != "Undo" || !strings.HasPrefix(b[0].Data, "ubah:") {
		t.Errorf("buttons = %+v, want Edit and Undo with the same callback data", b)
	}
	// The stored category is still the Indonesian one.
	if c := h.txs.txs[0].Category; c != parser.CatFood {
		t.Errorf("stored category = %q", c)
	}
	assertContains(t, h.sendEnglish("/help"), "How to use Sunrise Cash")
	assertContains(t, h.sendEnglish("/summary"), "Summary:")
	assertContains(t, h.sendEnglish("/deleteaccount"), "Delete your account?")
	assertContains(t, h.tapEnglish("hapusakun:tidak"), "OK, your account stays.")

	h.parser.result = parser.Result{Kind: parser.KindClarification, Clarification: "Berapa nominalnya?"}
	assertContains(t, h.sendEnglish("bakso"), "How much was it?")
}

func TestTelegramStaysIndonesian(t *testing.T) {
	h := newHarness(t)
	h.parser.result = expenseResult(15000, "bakso", parser.CatFood, 1)
	assertContains(t, h.send("bakso 15rb"), "Tercatat:\n• Pengeluaran bakso — Rp15.000 (Makanan & Minuman)")
	assertContains(t, h.send("/ringkas"), "Ringkasan:")
	// The English command names work in both.
	assertContains(t, h.send("/summary"), "Ringkasan:")
}

func TestEveryReplyHasAnEnglishVersion(t *testing.T) {
	src, err := os.ReadFile("service.go")
	if err != nil {
		t.Fatal(err)
	}
	// A reply built from a bare Indonesian literal would reach the web untranslated.
	bare := regexp.MustCompile(`(?:text\(|Text:\s*|timezonePrompt\()"([A-Za-z][^"]* [^"]*)"`)
	for _, m := range bare.FindAllStringSubmatch(string(src), -1) {
		t.Errorf("reply without say(): %q", m[1])
	}
}

func TestEveryParserQuestionHasAnEnglishVersion(t *testing.T) {
	var questions []string
	for _, file := range []string{"../parser/rules.go", "../parser/parser.go"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile("clarify\\(\"([^\"]+)\"\\)|fallbackQuestion = `([^`]+)`").FindAllStringSubmatch(string(src), -1) {
			questions = append(questions, m[1]+m[2])
		}
	}
	if len(questions) < 5 {
		t.Fatalf("found only %d parser questions; did the source change shape?", len(questions))
	}
	for _, q := range questions {
		if _, ok := clarifications[q]; !ok {
			t.Errorf("no English version of the parser question %q", q)
		}
	}
}

func TestEveryCategoryHasAnEnglishName(t *testing.T) {
	for _, c := range append(append([]string{}, parser.ExpenseCategories...), parser.IncomeCategories...) {
		en, ok := CategoryNames[c]
		if !ok || en == "" || !unicode.IsUpper([]rune(en)[0]) {
			t.Errorf("category %q has English name %q", c, en)
		}
	}
}
