package parser

import "testing"

// RUPI-509: "pemasukan 500rb" was stored as spending.
func TestIncomeIsRecognised(t *testing.T) {
	cases := map[string]TransactionType{
		"pemasukan 500rb":                 TypeIncome,
		"pemasukkan 500rb":                TypeIncome, // the common misspelling
		"Pemasukan: 1jt dari ortu":        TypeIncome,
		"pendapatan freelance 750rb":      TypeIncome,
		"penghasilan jualan 200rb":        TypeIncome,
		"income 300k":                     TypeIncome,
		"salary 2jt":                      TypeIncome,
		"+500rb":                          TypeIncome,
		"+ 1,5jt uang saku":               TypeIncome,
		"jualan stiker 300rb":             TypeIncome,
		"bonus 100rb":                     TypeIncome,
		"thr dari om 1jt":                 TypeIncome,
		"gaji 3jt":                        TypeIncome,
		"dapet transferan ortu 1,5jt":     TypeIncome,
		"beli bakso 15rb":                 TypeExpense,
		"beli jualan temen 20rb":          TypeExpense,
		"bayar gaji art 500rb":            TypeExpense,
		"pengeluaran 50rb":                TypeExpense,
		"uang keluar 20rb buat parkir":    TypeExpense,
		"expense lunch 20k":               TypeExpense,
		"pemasukan dari bayar utang 50rb": TypeIncome, // the outright marker wins
		"makan 20rb":                      TypeExpense,
		"kasih tip ojol 5rb":              TypeExpense,
	}
	for in, want := range cases {
		res := parse(in)
		if res.Kind != KindTransactions || len(res.Transactions) != 1 {
			t.Errorf("%q: kind %v with %d transactions", in, res.Kind, len(res.Transactions))
			continue
		}
		if got := res.Transactions[0]; got.Type != want {
			t.Errorf("%q: type %v, want %v", in, got.Type, want)
		}
	}
}

func TestIncomeCategoriesFromNewWords(t *testing.T) {
	cases := map[string]string{
		"jualan stiker 300rb": CatSalary,
		"salary 2jt":          CatSalary,
		"pemasukan 500rb":     CatOther,
		"scholarship 1jt":     CatScholarship,
		// The examples on the web app's home screen.
		"income 500k from parents": CatAllowance,
		"+2jt salary":              CatSalary,
	}
	for in, want := range cases {
		res := parse(in)
		if len(res.Transactions) != 1 || res.Transactions[0].Category != want {
			t.Errorf("%q: %+v, want category %s", in, res.Transactions, want)
		}
	}
}

func TestIncomeQueries(t *testing.T) {
	for _, in := range []string{"total pemasukkan bulan ini", "berapa pemasukan minggu ini", "total income bulan ini"} {
		res := parse(in)
		if res.Kind != KindQuery || res.Query.Type != TypeIncome {
			t.Errorf("%q: %+v", in, res)
		}
	}
}
