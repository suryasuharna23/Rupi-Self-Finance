// Command eval measures parser accuracy against a labelled dataset (NFR-03)
// and the share of messages handled by the rule path alone (NFR-04).
//
//	go run ./cmd/eval -dataset testdata/eval/dataset.jsonl
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/suryasuharna23/rupi/internal/parser"
)

type expectedTx struct {
	Type     string `json:"type"`
	Amount   int64  `json:"amount"`
	Category string `json:"category"`
	Date     string `json:"date"` // YYYY-MM-DD in the user's local time zone
}

type example struct {
	Source       string                     `json:"source"` // "synthetic" or empty for the requirements-document seed
	Text         string                     `json:"text"`
	Kind         string                     `json:"kind"`
	Transactions []expectedTx               `json:"transactions"`
	Context      []parser.RecentTransaction `json:"context"`
	Correction   *expectedCorrection        `json:"correction"`
}

type expectedCorrection struct {
	Field       string `json:"field"`
	Amount      int64  `json:"amount"`
	Category    string `json:"category"`
	Description string `json:"description"`
	DaysAgo     int    `json:"days_ago"`
}

var kindNames = map[parser.Kind]string{
	parser.KindTransactions:  "transactions",
	parser.KindQuery:         "query",
	parser.KindCorrection:    "correction",
	parser.KindClarification: "clarification",
	parser.KindSmallTalk:     "small_talk",
}

// A fixed clock makes relative-date labels reproducible across CI runs.
var evaluationNow = time.Date(2026, time.October, 30, 20, 0, 0, 0, time.FixedZone("WIB", 7*3600))

func main() {
	path := flag.String("dataset", "testdata/eval/dataset.jsonl", "labelled JSONL file")
	minAccuracy := flag.Float64("min-accuracy", 0.95, "minimum extraction accuracy; exit 1 below it")
	minCategory := flag.Float64("min-category", 0.85, "minimum category accuracy; exit 1 below it")
	minRule := flag.Float64("min-rule", 0.60, "minimum rule-path share; exit 1 below it")
	phase1Gate := flag.Bool("phase1-gate", false, "also require 300 examples and 10 per built-in category")
	verbose := flag.Bool("v", false, "print every mistake")
	withLLM := flag.Bool("llm", false, "also use the configured OpenAI fallback (requires OPENAI_API_KEY)")
	flag.Parse()

	examples, err := load(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	now := evaluationNow
	var fullParser *parser.Parser
	if *withLLM {
		key := os.Getenv("OPENAI_API_KEY")
		if key == "" {
			fmt.Fprintln(os.Stderr, "OPENAI_API_KEY is required with -llm")
			os.Exit(2)
		}
		fullParser = parser.New(parser.NewOpenAI(key, os.Getenv("OPENAI_MODEL"), os.Getenv("OPENAI_API_URL"), nil))
	}
	var correct, txTotal, extracted, amountCorrect, typeCorrect, dateCorrect, catCorrect, ruleHandled int
	categoryCounts := map[string]int{}
	synthetic := 0
	for _, ex := range examples {
		if ex.Source == "synthetic" {
			synthetic++
		}
		for _, tx := range ex.Transactions {
			categoryCounts[tx.Type+":"+tx.Category]++
		}
		req := parser.Request{Text: ex.Text, Location: now.Location(), ReceivedAt: now, Context: ex.Context}
		res, ok := parser.ParseRules(req)
		if ok {
			ruleHandled++
		}
		if fullParser != nil {
			res = fullParser.Parse(context.Background(), req)
		}
		if kindNames[res.Kind] != ex.Kind {
			report(*verbose, ex.Text, "kind %q, expected %q", kindNames[res.Kind], ex.Kind)
			txTotal += len(ex.Transactions)
			continue
		}
		allOK := len(res.Transactions) == len(ex.Transactions)
		if ex.Correction != nil {
			c := res.Correction
			want := ex.Correction
			if c == nil || c.Field != want.Field || (want.Amount != 0 && c.NewAmount != want.Amount) || (want.Category != "" && c.NewCategory != want.Category) || (want.Description != "" && c.NewDescription != want.Description) || (want.Field == "occurred_at" && c.NewDate.Format("2006-01-02") != now.AddDate(0, 0, -want.DaysAgo).Format("2006-01-02")) {
				allOK = false
				report(*verbose, ex.Text, "correction %+v, expected %+v", c, want)
			}
		}
		for i, want := range ex.Transactions {
			txTotal++
			if i >= len(res.Transactions) {
				continue
			}
			got := res.Transactions[i]
			amountOK := got.Amount == want.Amount
			typeOK := got.Type.String() == want.Type
			dateOK := got.OccurredAt.In(now.Location()).Format("2006-01-02") == want.Date
			categoryOK := got.Category == want.Category
			if amountOK {
				amountCorrect++
			}
			if typeOK {
				typeCorrect++
			}
			if dateOK {
				dateCorrect++
			}
			if categoryOK {
				catCorrect++
			}
			if amountOK && typeOK && dateOK {
				extracted++
			}
			if !amountOK || !typeOK {
				allOK = false
				report(*verbose, ex.Text, "tx[%d] %s %d, expected %s %d", i, got.Type, got.Amount, want.Type, want.Amount)
			}
			if !dateOK {
				allOK = false
				report(*verbose, ex.Text, "tx[%d] date %s, expected %s", i, got.OccurredAt.In(now.Location()).Format("2006-01-02"), want.Date)
			}
			if !categoryOK {
				allOK = false
				report(*verbose, ex.Text, "tx[%d] category %q, expected %q", i, got.Category, want.Category)
			}
		}
		if allOK {
			correct++
		}
	}

	n := len(examples)
	coveredCategories := 0
	for _, category := range parser.ExpenseCategories {
		if categoryCounts["EXPENSE:"+category] >= 10 {
			coveredCategories++
		}
	}
	for _, category := range parser.IncomeCategories {
		if categoryCounts["INCOME:"+category] >= 10 {
			coveredCategories++
		}
	}
	totalCategories := len(parser.ExpenseCategories) + len(parser.IncomeCategories)
	extraction := ratio(extracted, txTotal)
	fmt.Printf("examples            : %d (MVP dataset target: 300; %d synthetic, %d from the requirements document)\n", n, synthetic, n-synthetic)
	fmt.Printf("messages correct    : %d/%d (%.1f%%)\n", correct, n, 100*ratio(correct, n))
	fmt.Printf("tx extraction       : %d/%d (%.1f%%, target >= 95%%)\n", extracted, txTotal, 100*extraction)
	fmt.Printf("amount              : %d/%d (%.1f%%)\n", amountCorrect, txTotal, 100*ratio(amountCorrect, txTotal))
	fmt.Printf("type                : %d/%d (%.1f%%)\n", typeCorrect, txTotal, 100*ratio(typeCorrect, txTotal))
	fmt.Printf("date                : %d/%d (%.1f%%)\n", dateCorrect, txTotal, 100*ratio(dateCorrect, txTotal))
	fmt.Printf("category            : %d/%d (%.1f%%, target >= 85%%)\n", catCorrect, txTotal, 100*ratio(catCorrect, txTotal))
	fmt.Printf("handled by rules    : %d/%d (%.1f%%, target >= 60%%)\n", ruleHandled, n, 100*ratio(ruleHandled, n))
	fmt.Printf("category coverage   : %d/%d with >=10 examples\n", coveredCategories, totalCategories)
	if extraction < *minAccuracy || ratio(catCorrect, txTotal) < *minCategory || ratio(ruleHandled, n) < *minRule || (*phase1Gate && (n < 300 || coveredCategories < totalCategories)) {
		os.Exit(1)
	}
}

func load(path string) ([]example, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []example
	sc := bufio.NewScanner(f)
	for line := 1; sc.Scan(); line++ {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var ex example
		if err := json.Unmarshal(sc.Bytes(), &ex); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		for i, tx := range ex.Transactions {
			if _, err := time.Parse("2006-01-02", tx.Date); err != nil {
				return nil, fmt.Errorf("%s:%d transaction %d: invalid or missing date %q", path, line, i, tx.Date)
			}
		}
		out = append(out, ex)
	}
	return out, sc.Err()
}

func report(verbose bool, text, format string, args ...any) {
	if verbose {
		fmt.Printf("  ✗ %q: %s\n", text, fmt.Sprintf(format, args...))
	}
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 1
	}
	return float64(a) / float64(b)
}
