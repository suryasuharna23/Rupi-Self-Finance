# RUPI-509 · Income that is recorded as spending

| Phase | Priority | Size | References |
| --- | --- | --- | --- |
| 5 · Advanced features | P1 | S | RUPI-508 |

## Problem
"pemasukkan 500rb" was stored as spending. The rule parser marks a message as income only by a
list of words, and "pemasukan" (or its common misspelling "pemasukkan") was not on it. There was
also no way to fix the type afterwards: neither the chat nor the web app could change it.

## Scope
- **Parser:**
  - Words that say it outright win: pemasukan, pemasukkan, pendapatan, penghasilan, income.
  - "pengeluaran", "keluar", "expense" and "spent" say spending.
  - New income words:
    - receiving: gaji, bonus, thr, received, earned;
    - selling and returns: jual/jualan, untung, refund, cashback;
    - English categories: salary, allowance, scholarship.
  - A signed amount ("+500rb") is income.
  - "beli" and "bayar" (or "buy"/"pay") outweigh the weaker income words, so "beli jualan temen
    20rb" stays spending.
  - ":" and brackets now separate words ("Pemasukan: 1jt").
  - English allowance and salary words pick the category ("income 500k from parents" → Allowance).
- **Store:** `UpdateType` changes the type and moves the transaction to a category of the new
  type in one database transaction, with two audit rows (type and category).
- **Web API:** `POST /api/transactions/{id}` accepts `type`. Without a category, the description
  picks one of the new type.
- **Web app:**
  - The table's amount cell has a − / + button that switches spending and income.
  - The edit form has the Expense/Income switch.
  - Home shows income examples.
- **Chat:** the Edit menu has "Jadikan pemasukan" / "Make it income" (or the reverse) where the
  store supports it. The gRPC client does not yet, so the Kubernetes path leaves the button out.

## Acceptance criteria
- [x] Every case in `internal/parser/income_test.go` holds, and the earlier parser tests still pass.
- [x] A type change with a category of the wrong type is refused and changes nothing.
- [x] Someone else's transaction cannot be changed.
- [x] Checked in the browser:
  - [x] "pemasukkan 500rb" is recorded as income;
  - [x] the chat button and the table button both switch the type.
