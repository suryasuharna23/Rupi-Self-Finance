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
}

type example struct {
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

func main() {
	path := flag.String("dataset", "testdata/eval/dataset.jsonl", "labelled JSONL file")
	minAccuracy := flag.Float64("min-accuracy", 0.95, "minimum extraction accuracy; exit 1 below it")
	verbose := flag.Bool("v", false, "print every mistake")
	withLLM := flag.Bool("llm", false, "also use the configured OpenAI fallback (requires OPENAI_API_KEY)")
	flag.Parse()

	examples, err := load(*path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	now := time.Now().In(time.FixedZone("WIB", 7*3600))
	var fullParser *parser.Parser
	if *withLLM {
		key := os.Getenv("OPENAI_API_KEY")
		if key == "" {
			fmt.Fprintln(os.Stderr, "OPENAI_API_KEY is required with -llm")
			os.Exit(2)
		}
		fullParser = parser.New(parser.NewOpenAI(key, os.Getenv("OPENAI_MODEL"), os.Getenv("OPENAI_API_URL"), nil))
	}
	var correct, txTotal, txCorrect, catCorrect, ruleHandled int
	for _, ex := range examples {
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
			if got.Amount == want.Amount && got.Type.String() == want.Type {
				txCorrect++
			} else {
				allOK = false
				report(*verbose, ex.Text, "tx[%d] %s %d, expected %s %d", i, got.Type, got.Amount, want.Type, want.Amount)
			}
			if got.Category == want.Category {
				catCorrect++
			} else {
				report(*verbose, ex.Text, "tx[%d] category %q, expected %q", i, got.Category, want.Category)
			}
		}
		if allOK {
			correct++
		}
	}

	n := len(examples)
	extraction := ratio(txCorrect, txTotal)
	fmt.Printf("examples            : %d (MVP dataset target: 300)\n", n)
	fmt.Printf("messages correct    : %d/%d (%.1f%%)\n", correct, n, 100*ratio(correct, n))
	fmt.Printf("tx extraction       : %d/%d (%.1f%%, target >= 95%%)\n", txCorrect, txTotal, 100*extraction)
	fmt.Printf("category            : %d/%d (%.1f%%, target >= 85%%)\n", catCorrect, txTotal, 100*ratio(catCorrect, txTotal))
	fmt.Printf("handled by rules    : %d/%d (%.1f%%, target >= 60%%)\n", ruleHandled, n, 100*ratio(ruleHandled, n))
	if extraction < *minAccuracy {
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
