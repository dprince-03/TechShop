package b2b

import (
	"fmt"
	"strings"

	"github.com/johnfercher/maroto/v2"
	"github.com/johnfercher/maroto/v2/pkg/components/col"
	"github.com/johnfercher/maroto/v2/pkg/components/line"
	"github.com/johnfercher/maroto/v2/pkg/components/row"
	"github.com/johnfercher/maroto/v2/pkg/components/text"
	"github.com/johnfercher/maroto/v2/pkg/config"
	"github.com/johnfercher/maroto/v2/pkg/consts/align"
	"github.com/johnfercher/maroto/v2/pkg/consts/fontstyle"
	"github.com/johnfercher/maroto/v2/pkg/core"
	"github.com/johnfercher/maroto/v2/pkg/props"
)

// renderPDF draws an invoice (tax or proforma) as an A4 PDF. Amounts use "NGN" because the
// built-in PDF fonts have no naira sign.
func (s *Service) renderPDF(inv Invoice) ([]byte, error) {
	title := "TAX INVOICE"
	if inv.Kind == "proforma" {
		title = "PROFORMA INVOICE"
	}
	cfg := config.NewBuilder().WithPageNumber().WithLeftMargin(15).WithRightMargin(15).WithTopMargin(15).
		WithTitle(title+" "+inv.Number, true).WithAuthor(s.d.Cfg.InvoiceIssuerName, true).Build()
	m := maroto.New(cfg)

	small := props.Text{Size: 8}
	bold := props.Text{Size: 9, Style: fontstyle.Bold}
	right := props.Text{Size: 9, Align: align.Right}
	rightBold := props.Text{Size: 9, Align: align.Right, Style: fontstyle.Bold}

	issuer := []string{s.d.Cfg.InvoiceIssuerName}
	for _, f := range [][2]string{{"", s.d.Cfg.InvoiceIssuerAddress}, {"RC ", s.d.Cfg.InvoiceIssuerRC}, {"TIN ", s.d.Cfg.InvoiceIssuerTIN}} {
		if f[1] != "" {
			issuer = append(issuer, f[0]+f[1])
		}
	}
	buyer := []string{inv.BillTo.LegalName, inv.BillTo.Address}
	if inv.BillTo.RCNumber != "" {
		buyer = append(buyer, "CAC "+inv.BillTo.RCNumber)
	}
	if inv.BillTo.TIN != "" {
		buyer = append(buyer, "TIN "+inv.BillTo.TIN)
	}
	if inv.BillTo.Email != "" {
		buyer = append(buyer, inv.BillTo.Email)
	}

	m.AddRows(
		row.New(12).Add(
			text.NewCol(7, s.d.Cfg.InvoiceIssuerName, props.Text{Size: 16, Style: fontstyle.Bold}),
			text.NewCol(5, title, props.Text{Size: 14, Style: fontstyle.Bold, Align: align.Right}),
		),
		row.New(5).Add(col.New(7), text.NewCol(5, "Invoice "+inv.Number, right)),
		row.New(5).Add(col.New(7), text.NewCol(5, "Order "+inv.OrderNumber, right)),
		row.New(5).Add(col.New(7), text.NewCol(5, "Issued "+inv.IssuedAt.In(lagos).Format("2 Jan 2006"), right)),
		row.New(5).Add(col.New(7), text.NewCol(5, dueLabel(inv)+inv.DueAt.In(lagos).Format("2 Jan 2006"), rightBold)),
		row.New(6),
		row.New(5).Add(text.NewCol(6, "From", bold), text.NewCol(6, "Bill to", bold)),
	)
	for i := 0; i < max(len(issuer), len(buyer)); i++ {
		m.AddRow(4.5, text.NewCol(6, at(issuer, i), small), text.NewCol(6, at(buyer, i), small))
	}
	m.AddRows(row.New(6), line.NewRow(1))

	m.AddRow(6,
		text.NewCol(6, "Item", bold),
		text.NewCol(1, "Qty", rightBold),
		text.NewCol(2, "Unit price", rightBold),
		text.NewCol(3, "Amount", rightBold),
	)
	rows := make([]core.Row, 0, len(inv.Lines))
	for _, l := range inv.Lines {
		rows = append(rows, row.New(6).Add(
			text.NewCol(6, l.Description+"  ("+l.SKU+")", props.Text{Size: 8}),
			text.NewCol(1, fmt.Sprint(l.Quantity), right),
			text.NewCol(2, ngn(l.UnitPriceKobo), right),
			text.NewCol(3, ngn(l.LineTotalKobo), right),
		))
	}
	m.AddRows(rows...)
	if inv.DeliveryFeeKobo > 0 {
		m.AddRow(6, text.NewCol(9, "Delivery", props.Text{Size: 8}), text.NewCol(3, ngn(inv.DeliveryFeeKobo), right))
	}
	m.AddRows(line.NewRow(2))

	total := func(label, v string, p props.Text) core.Row {
		return row.New(6).Add(col.New(6), text.NewCol(3, label, p), text.NewCol(3, v, p))
	}
	m.AddRows(
		total("Subtotal (before VAT)", ngn(inv.SubtotalKobo), right),
		total(fmt.Sprintf("VAT %s%%", pct(s.d.Cfg.VATBps)), ngn(inv.VATKobo), right),
		total("Total", ngn(inv.TotalKobo), rightBold),
	)
	if inv.Kind == "tax" {
		m.AddRows(total("Paid", ngn(inv.PaidKobo), right), total("Balance due", ngn(inv.BalanceKobo), rightBold))
	}
	m.AddRows(row.New(10))
	notes := []string{"Prices include VAT. VAT applies to goods; delivery is shown separately."}
	if inv.Kind == "proforma" {
		notes = append(notes, "This proforma is not a tax invoice. Items are held until the date above.")
	}
	if inv.IRN != nil {
		notes = append(notes, "IRN: "+*inv.IRN)
	}
	m.AddRows(text.NewRow(5, strings.Join(notes, " "), props.Text{Size: 7}))

	doc, err := m.Generate()
	if err != nil {
		return nil, err
	}
	return doc.GetBytes(), nil
}

func dueLabel(inv Invoice) string {
	switch {
	case inv.Kind == "proforma":
		return "Pay by "
	case inv.Status == "paid":
		return "Paid · "
	default:
		return "Due "
	}
}

func at(xs []string, i int) string {
	if i < len(xs) {
		return xs[i]
	}
	return ""
}

// ngn formats kobo as "NGN 1,234,567.00".
func ngn(kobo int64) string {
	neg := kobo < 0
	if neg {
		kobo = -kobo
	}
	n := fmt.Sprint(kobo / 100)
	for i := len(n) - 3; i > 0; i -= 3 {
		n = n[:i] + "," + n[i:]
	}
	out := fmt.Sprintf("NGN %s.%02d", n, kobo%100)
	if neg {
		return "-" + out
	}
	return out
}

// pct turns basis points into a percentage string (750 → "7.5").
func pct(bps int) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", float64(bps)/100), "0"), ".")
}
