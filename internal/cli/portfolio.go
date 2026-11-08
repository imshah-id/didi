package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/phbpx/didi/internal/csvout"
	"github.com/phbpx/didi/internal/portfolio"
	"github.com/phbpx/didi/internal/types/civil"
	"github.com/phbpx/didi/internal/types/dec"
)

const portfolioUsage = `didi portfolio — movements recorded by you; positions, cost and cash derived (PRD-F11, ADR-0002)

Usage: didi portfolio <subcommand> [flags]   (every subcommand takes --portfolio NAME; default "principal")

  create NAME [--desc D]                                   new named portfolio
  list                                                      portfolios and their movement counts
  add TYPE ... --date D [--fees F] [--account A] [--note N] [--reason R] [--isin I]
      add compra|venda|subscricao TICKER QTY @ PRICE        e.g. add compra PETR4 100 @ 36.50 --date 2024-03-05 --fees 4.90
      add transferencia_entrada TICKER QTY --value COST     custody transfer in, with its acquisition cost
      add transferencia_saida TICKER QTY
      add venda_fracao TICKER --event ID --value V           auction proceeds of the fraction left by stock event ID
      add provento_recebido TICKER --value V                 what actually arrived (replaces the estimate of that date)
      add aporte|retirada VALUE                              explicit cash flow
  cancel ID --reason R                                      nothing is deleted; the book is replayed without it
  import FILE.csv [--reason R]                              columns: date,type,isin|codneg,quantity,price,fees,value,account,note,event_id
  movements [--from D] [--to D] [--all]                     recorded movements (raw)
  positions [--at D]                                        positions, average cost, valuation, cash, flows
  statement [--from D] [--to D]                             movements, applied events, income and flows with running cash
`

func (a *app) cmdPortfolio(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.stderr, portfolioUsage)
		return 2
	}
	sub, rest := args[0], args[1:]
	pf := portfolio.New(a.db)
	switch sub {
	case "create":
		fs := a.flags("portfolio create")
		desc := fs.String("desc", "", "description")
		pos, ok := a.parse(fs, rest)
		if !ok || len(pos) != 1 {
			fmt.Fprintln(a.stderr, "usage: didi portfolio create NAME [--desc D]")
			return 2
		}
		p, err := pf.CreatePortfolio(ctx, pos[0], *desc)
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(p)
			return 0
		}
		fmt.Fprintf(a.stdout, "portfolio %q created (#%d)\n", p.Name, p.ID)
		return 0
	case "list":
		res, err := pf.ListPortfolios(ctx)
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(res)
			return 0
		}
		tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tMOVEMENTS\tFIRST\tLAST\tDESCRIPTION")
		for _, p := range res.Portfolios {
			fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\n", p.Name, p.Movements, p.FirstDate, p.LastDate, p.Description)
		}
		tw.Flush()
		fmt.Fprintf(a.stdout, "%d portfolio(s) · revision %d\n", len(res.Portfolios), res.Revision)
		return 0
	case "add":
		return a.portfolioAdd(ctx, pf, rest)
	case "cancel":
		fs := a.flags("portfolio cancel")
		reason := fs.String("reason", "", "why (required)")
		pos, ok := a.parse(fs, rest)
		if !ok || len(pos) != 1 {
			fmt.Fprintln(a.stderr, "usage: didi portfolio cancel ID --reason R")
			return 2
		}
		id, err := strconv.ParseInt(pos[0], 10, 64)
		if err != nil {
			return a.fail(fmt.Errorf("bad movement id %q", pos[0]))
		}
		if err := pf.Cancel(ctx, id, *reason); err != nil {
			return a.fail(err)
		}
		fmt.Fprintf(a.stdout, "movement #%d cancelled (base revision bumped)\n", id)
		return 0
	case "import":
		fs := a.flags("portfolio import")
		name := fs.String("portfolio", "", "portfolio name (default principal)")
		reason := fs.String("reason", "", "where the file comes from (audit trail)")
		pos, ok := a.parse(fs, rest)
		if !ok || len(pos) != 1 {
			fmt.Fprintln(a.stderr, "usage: didi portfolio import FILE.csv [--portfolio P] [--reason R]")
			return 2
		}
		res, err := pf.ImportCSV(ctx, *name, pos[0], *reason)
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(res)
			return 0
		}
		fmt.Fprintf(a.stdout, "%s %s → %s: %d line(s) · %d movement(s) created · %d duplicate(s) · base revision %d\n", res.Status, res.FileName, res.Portfolio, res.Lines, res.Created, res.Duplicates, res.Revision)
		return 0
	case "movements":
		fs := a.flags("portfolio movements")
		name := fs.String("portfolio", "", "portfolio name")
		from := fs.String("from", "", "first date")
		to := fs.String("to", "", "last date")
		all := fs.Bool("all", false, "include cancelled")
		if _, ok := a.parse(fs, rest); !ok {
			return 2
		}
		p := portfolio.MovementsParams{Portfolio: *name, All: *all}
		var err error
		if p.From, err = optDate(*from); err != nil {
			return a.fail(err)
		}
		if p.To, err = optDate(*to); err != nil {
			return a.fail(err)
		}
		res, err := pf.Movements(ctx, p)
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(res)
			return 0
		}
		tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tDATE\tTYPE\tTICKER\tQTY\tPRICE\tFEES\tVALUE\tSTATUS\tNOTE")
		for _, m := range res.Movements {
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", m.ID, m.TradeDate, m.Type, m.CodNeg, i64(m.Quantity), cents(m.Price), m.Fees, cents(m.Value), m.Status, strings.TrimSpace(m.Note+" "+m.Reason))
		}
		tw.Flush()
		fmt.Fprintf(a.stdout, "%d movement(s) · %s · revision %d\n", len(res.Movements), res.Portfolio.Name, res.Revision)
		return 0
	case "positions":
		return a.portfolioPositions(ctx, pf, rest)
	case "statement":
		return a.portfolioStatement(ctx, pf, rest)
	case "-h", "--help", "help":
		fmt.Fprint(a.stdout, portfolioUsage)
		return 0
	default:
		fmt.Fprintf(a.stderr, "didi portfolio: unknown subcommand %q\n\n%s", sub, portfolioUsage)
		return 2
	}
}

func (a *app) portfolioAdd(ctx context.Context, pf *portfolio.Service, args []string) int {
	fs := a.flags("portfolio add")
	name := fs.String("portfolio", "", "portfolio name (default principal)")
	date := fs.String("date", "", "trade date (required)")
	fees := fs.String("fees", "", "brokerage + exchange fees, as informed")
	value := fs.String("value", "", "cash amount (aporte, retirada, provento_recebido, venda_fracao) or cost (transferencia_entrada)")
	isin := fs.String("isin", "", "ISIN instead of ticker")
	event := fs.Int64("event", 0, "stock event id (venda_fracao)")
	account := fs.String("account", "", "broker / account")
	note := fs.String("note", "", "free note")
	reason := fs.String("reason", "", "audit note")
	pos, ok := a.parse(fs, args)
	if !ok || len(pos) == 0 {
		fmt.Fprint(a.stderr, portfolioUsage)
		return 2
	}
	n := portfolio.NewMovement{Portfolio: *name, Type: pos[0], ISIN: *isin, EventID: *event, Account: *account, Note: *note, Reason: *reason}
	var err error
	if n.TradeDate, err = optDate(*date); err != nil {
		return a.fail(err)
	}
	if *fees != "" {
		if n.Fees, err = dec.ParseDecimal(strings.ReplaceAll(*fees, ",", ".")); err != nil {
			return a.fail(fmt.Errorf("bad fees %q", *fees))
		}
	}
	if *value != "" {
		if n.Value, err = dec.ParseDecimal(strings.ReplaceAll(*value, ",", ".")); err != nil {
			return a.fail(fmt.Errorf("bad value %q", *value))
		}
	}
	// Positional shape by type: [TICKER] [QTY] [@] [PRICE] [VALUE]
	rest := pos[1:]
	var clean []string
	for _, t := range rest {
		if t != "@" {
			clean = append(clean, t)
		}
	}
	typ := strings.ToLower(n.Type)
	instrument := typ != portfolio.TypeDeposit && typ != portfolio.TypeWithdrawal
	quantity := typ == portfolio.TypeBuy || typ == portfolio.TypeSell || typ == portfolio.TypeSubscription || typ == portfolio.TypeTransferIn || typ == portfolio.TypeTransferOut
	price := typ == portfolio.TypeBuy || typ == portfolio.TypeSell || typ == portfolio.TypeSubscription
	next := func(what string) (string, bool) {
		if len(clean) == 0 {
			fmt.Fprintf(a.stderr, "didi portfolio add %s: missing %s\n", typ, what)
			return "", false
		}
		v := clean[0]
		clean = clean[1:]
		return v, true
	}
	if instrument && n.ISIN == "" {
		if n.CodNeg, ok = next("TICKER (or --isin)"); !ok {
			return 2
		}
	}
	if quantity {
		s, ok := next("QTY")
		if !ok {
			return 2
		}
		if n.Quantity, err = strconv.ParseInt(s, 10, 64); err != nil {
			return a.fail(fmt.Errorf("bad quantity %q", s))
		}
	}
	if price {
		s, ok := next("PRICE")
		if !ok {
			return 2
		}
		if n.Price, err = dec.ParseDecimal(strings.ReplaceAll(s, ",", ".")); err != nil {
			return a.fail(fmt.Errorf("bad price %q", s))
		}
	}
	if !quantity && !price && *value == "" && len(clean) > 0 {
		s, _ := next("VALUE")
		if n.Value, err = dec.ParseDecimal(strings.ReplaceAll(s, ",", ".")); err != nil {
			return a.fail(fmt.Errorf("bad value %q", s))
		}
	}
	if len(clean) > 0 {
		return a.fail(fmt.Errorf("unexpected argument(s): %s", strings.Join(clean, " ")))
	}
	m, err := pf.Add(ctx, n)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(m)
		return 0
	}
	fmt.Fprintf(a.stdout, "movement #%d recorded: %s %s %s qty %s price %s fees %s value %s (revision %v)\n",
		m.ID, m.TradeDate, m.Type, m.CodNeg+" "+m.ISIN, i64(m.Quantity), cents(m.Price), m.Fees, cents(m.Value), deref64(m.Revision))
	return 0
}

func (a *app) portfolioPositions(ctx context.Context, pf *portfolio.Service, args []string) int {
	fs := a.flags("portfolio positions")
	name := fs.String("portfolio", "", "portfolio name")
	at := fs.String("at", "", "reference date (default: last observation in the base)")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	p := portfolio.PositionsParams{Portfolio: *name}
	var err error
	if p.At, err = optDate(*at); err != nil {
		return a.fail(err)
	}
	res, err := pf.Positions(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		t := csvout.Table{Header: []string{"isin", "codneg", "quantity", "cost", "average_price", "last_close", "last_close_date", "stale_days", "market_value", "unrealized", "realized", "income_estimated", "income_recorded", "fees_informed"}}
		for _, x := range res.Positions {
			t.Rows = append(t.Rows, []string{x.ISIN, x.CodNeg, strconv.FormatInt(x.Quantity, 10), x.Cost.String(), x.AveragePrice, cents(x.LastClose), dateOrEmpty(x.LastCloseDate),
				strconv.Itoa(x.StaleDays), cents(x.MarketValue), cents(x.Unrealized), x.Realized.String(), x.IncomeEstimated.String(), x.IncomeRecorded.String(), strconv.FormatBool(x.FeesInformed)})
		}
		return a.writeCSV(t)
	}
	fmt.Fprintf(a.stdout, "portfolio %s · at %s · revision %d\n", res.Portfolio.Name, res.At, res.Revision)
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TICKER\tQTY\tAVG\tCOST\tLAST\tDATE\tVALUE\tUNREAL\tREALIZED\tINCOME\tFRACTIONS")
	for _, x := range res.Positions {
		var fr []string
		for _, f := range x.Fractions {
			fr = append(fr, fmt.Sprintf("%s (#%d)", f.Quantity, f.EventID))
		}
		fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", x.CodNeg, x.Quantity, x.AveragePrice, x.Cost, cents(x.LastClose), dateOrEmpty(x.LastCloseDate),
			cents(x.MarketValue), cents(x.Unrealized), x.Realized, x.IncomeEstimated+x.IncomeRecorded, strings.Join(fr, " "))
	}
	tw.Flush()
	for _, c := range res.Closed {
		fmt.Fprintf(a.stdout, "closed %s: realized %s, income %s\n", c.CodNeg, c.Realized, c.IncomeEstimated+c.IncomeRecorded)
	}
	fmt.Fprintf(a.stdout, "cash %s · market value %s · total %s · cost %s · unrealized %s · realized %s · income %s (estimated %s, recorded %s)\n",
		res.Cash, res.TotalMarketValue, res.TotalValue, res.TotalCost, res.TotalUnrealized, res.TotalRealized, res.TotalIncomeEstimated+res.TotalIncomeRecorded, res.TotalIncomeEstimated, res.TotalIncomeRecorded)
	fmt.Fprintf(a.stdout, "deposits %s (implicit %s) · withdrawals %s · %d event(s) applied\n", res.Deposits, res.ImplicitDeposits, res.Withdrawals, len(res.EventsApplied))
	for _, w := range res.Warnings {
		fmt.Fprintln(a.stdout, "warning:", w)
	}
	return 0
}

func (a *app) portfolioStatement(ctx context.Context, pf *portfolio.Service, args []string) int {
	fs := a.flags("portfolio statement")
	name := fs.String("portfolio", "", "portfolio name")
	from := fs.String("from", "", "first date")
	to := fs.String("to", "", "last date (default: last observation in the base)")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	p := portfolio.StatementParams{Portfolio: *name}
	var err error
	if p.From, err = optDate(*from); err != nil {
		return a.fail(err)
	}
	if p.To, err = optDate(*to); err != nil {
		return a.fail(err)
	}
	res, err := pf.Statement(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		t := csvout.Table{Header: []string{"date", "kind", "type", "movement_id", "event_id", "isin", "codneg", "quantity_delta", "cash_delta", "cash_after", "implicit", "estimated", "description"}}
		for _, e := range res.Entries {
			t.Rows = append(t.Rows, []string{e.Date.String(), e.Kind, e.Type, i64(e.MovementID), i64(e.EventID), e.ISIN, e.CodNeg, strconv.FormatInt(e.QuantityDelta, 10),
				e.CashDelta.String(), e.CashAfter.String(), strconv.FormatBool(e.Implicit), strconv.FormatBool(e.Estimated), e.Description})
		}
		return a.writeCSV(t)
	}
	fmt.Fprintf(a.stdout, "portfolio %s · %s → %s · revision %d\n", res.Portfolio.Name, res.From, res.To, res.Revision)
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "DATE\tKIND\tTICKER\tQTY Δ\tCASH Δ\tCASH\tDESCRIPTION")
	for _, e := range res.Entries {
		flag := ""
		if e.Implicit {
			flag = " [implicit]"
		}
		if e.Estimated {
			flag = " [estimated]"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\t%s%s\n", e.Date, e.Kind, e.CodNeg, e.QuantityDelta, e.CashDelta, e.CashAfter, e.Description, flag)
	}
	tw.Flush()
	fmt.Fprintf(a.stdout, "%d entr(ies) · cash at %s: %s\n", len(res.Entries), res.To, res.Cash)
	for _, w := range res.Warnings {
		fmt.Fprintln(a.stdout, "warning:", w)
	}
	return 0
}

func (a *app) writeCSV(t csvout.Table) int {
	if err := csvout.Write(a.stdout, t, csvout.Options{Locale: a.locale}); err != nil {
		return a.fail(err)
	}
	return 0
}

func i64(p *int64) string {
	if p == nil {
		return ""
	}
	return strconv.FormatInt(*p, 10)
}

func cents(p *dec.Cents) string {
	if p == nil {
		return ""
	}
	return p.String()
}

func dateOrEmpty(d civil.Date) string {
	if d.IsZero() {
		return ""
	}
	return d.String()
}
