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

Usage: didi portfolio <subcommand> [flags]   (subcommands that read or write one portfolio take --portfolio NAME; default "principal")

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
  import FILE [--format didi|b3] [--with-trades] [--reason R]
                                                            didi: csv with date,type,isin|codneg,quantity,price,fees,value,account,note,event_id
                                                            b3: either extract of the B3 investor area (xlsx or csv), told apart by the header:
                                                                Negociação → compra/venda (no fees); Movimentação → incomes received, custody
                                                                transfers out, fraction auctions; stock events and settlements are reconciled with
                                                                the base, not recorded (--with-trades records settlements on their settlement date)
  movements [--from D] [--to D] [--all]                     recorded movements (raw)
  positions [--at D]                                        positions, average cost, valuation, cash, flows
  statement [--from D] [--to D]                             movements, applied events, income and flows with running cash
  income [--from D] [--to D] [--by month|type|isin]         distributions: estimated (events × position) and recorded, gross/IRRF/net
  performance [--from D] [--to D] [--benchmark CDI|BOVA11] [--real] [--rolling] [--cash-mode implicit|none]
                                                            TWR, MWR, CAGR, volatility, drawdown, result components; vs benchmark; IPCA-deflated
  sales [--year Y | --from D --to D]                        sales by month and asset class with the realized result (input for tax work, not tax)
  classes                                                   asset class of every ISIN in the book: rule (especi × BDI history) or override
  class TICKER|ISIN [CLASS] [--note N] [--unset]            show, fix (acao|unit|bdr|fii|fiagro|etf|cota|direito|recibo|bonus|desconhecida) or unfix a class

--json everywhere; --csv for positions, statement, income, sales, classes and performance --rolling.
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
		if a.printHelp(rest, "didi portfolio list") {
			return 0
		}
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
		format := fs.String("format", portfolio.FormatDidi, "didi (csv of PRD-F11 §6.2) | b3 (Negociação or Movimentação extract of the B3 investor area, xlsx or csv)")
		withTrades := fs.Bool("with-trades", false, "Movimentação extract: record 'Transferência - Liquidação' lines as compra/venda on the settlement date")
		pos, ok := a.parse(fs, rest)
		if !ok || len(pos) != 1 {
			fmt.Fprintln(a.stderr, "usage: didi portfolio import FILE [--format didi|b3] [--with-trades] [--portfolio P] [--reason R]")
			return 2
		}
		res, err := pf.Import(ctx, portfolio.ImportParams{Portfolio: *name, Path: pos[0], Format: *format, Reason: *reason, WithTrades: *withTrades})
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(res)
			return 0
		}
		label := res.Format
		if res.Extract != "" {
			label += " " + res.Extract
		}
		fmt.Fprintf(a.stdout, "%s %s (%s) → %s: %d line(s) · %d movement(s) created · %d duplicate(s) · %d skipped · %d reconciled · base revision %d\n", res.Status, res.FileName, label, res.Portfolio, res.Lines, res.Created, res.Duplicates, res.Skipped, len(res.Reconciled), res.Revision)
		const maxSkipped = 25
		for i, s := range res.Skipped_ {
			if i == maxSkipped {
				fmt.Fprintf(a.stdout, "skipped: … and %d more (use --json for the full list)\n", len(res.Skipped_)-maxSkipped)
				break
			}
			fmt.Fprintln(a.stdout, "skipped:", s)
		}
		for _, s := range res.Reconciled {
			fmt.Fprintln(a.stdout, "reconciled:", s)
		}
		for _, w := range res.Warnings {
			fmt.Fprintln(a.stdout, "warning:", w)
		}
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
	case "income":
		return a.portfolioIncome(ctx, pf, rest)
	case "performance":
		return a.portfolioPerformance(ctx, pf, rest)
	case "sales":
		return a.portfolioSales(ctx, pf, rest)
	case "classes":
		fs := a.flags("portfolio classes")
		name := fs.String("portfolio", "", "portfolio name")
		if _, ok := a.parse(fs, rest); !ok {
			return 2
		}
		res, err := pf.Classes(ctx, *name)
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(res)
			return 0
		}
		if a.csv {
			return a.writeCSV(csvout.Classes(res.Classes))
		}
		fmt.Fprintf(a.stdout, "portfolio %s · %d instrument(s) · revision %d\n", res.Portfolio.Name, len(res.Classes), res.Revision)
		a.printClasses(res.Classes)
		for _, w := range res.Warnings {
			fmt.Fprintln(a.stdout, "warning:", w)
		}
		fmt.Fprintln(a.stdout, "class by especi × BDI history (PRD-F11 §10.1); 'cota' is indeterminate in the base — fix with: didi portfolio class TICKER fii|fiagro|etf; input for tax work, not a tax computation (ADR-0002)")
		return 0
	case "class":
		fs := a.flags("portfolio class")
		note := fs.String("note", "", "why (kept with the override)")
		unset := fs.Bool("unset", false, "remove the override")
		pos, ok := a.parse(fs, rest)
		if !ok || len(pos) < 1 || len(pos) > 2 {
			fmt.Fprintln(a.stderr, "usage: didi portfolio class TICKER|ISIN [CLASS] [--note N] [--unset]")
			return 2
		}
		var ac *portfolio.AssetClass
		var err error
		switch {
		case *unset:
			ac, err = pf.UnsetClass(ctx, pos[0])
		case len(pos) == 2:
			ac, err = pf.SetClass(ctx, pos[0], pos[1], *note)
		default:
			ac, err = pf.ClassOf(ctx, pos[0])
		}
		if err != nil {
			return a.fail(err)
		}
		if a.json {
			a.emit(ac)
			return 0
		}
		a.printClasses([]portfolio.AssetClass{*ac})
		if ac.Warning != "" {
			fmt.Fprintln(a.stdout, "warning:", ac.Warning)
		}
		return 0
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
		return a.writeCSV(csvout.Positions(res.Positions))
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
	fmt.Fprintf(a.stdout, "deposits %s (implicit %s) · withdrawals %s", res.Deposits, res.ImplicitDeposits, res.Withdrawals)
	if res.TransfersIn != 0 || res.TransfersOut != 0 {
		fmt.Fprintf(a.stdout, " · in kind +%s −%s", res.TransfersIn, res.TransfersOut)
	}
	fmt.Fprintf(a.stdout, " · %d event(s) applied\n", len(res.EventsApplied))
	for _, w := range res.Warnings {
		fmt.Fprintln(a.stdout, "warning:", w)
	}
	return 0
}

func (a *app) portfolioIncome(ctx context.Context, pf *portfolio.Service, args []string) int {
	fs := a.flags("portfolio income")
	name := fs.String("portfolio", "", "portfolio name")
	from := fs.String("from", "", "first credit date")
	to := fs.String("to", "", "last credit date (default: last observation in the base)")
	by := fs.String("by", "", "group: month | type | isin")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	p := portfolio.IncomeParams{Portfolio: *name, By: *by}
	var err error
	if p.From, err = optDate(*from); err != nil {
		return a.fail(err)
	}
	if p.To, err = optDate(*to); err != nil {
		return a.fail(err)
	}
	res, err := pf.Income(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		return a.writeCSV(csvout.Income(res.Items))
	}
	fmt.Fprintf(a.stdout, "portfolio %s · income %s → %s · revision %d\n", res.Portfolio.Name, res.From, res.To, res.Revision)
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "DATE\tTICKER\tTYPE\tQTY\tUNIT\tGROSS\tIRRF\tNET\tSTATUS")
	for _, it := range res.Items {
		status := "recorded"
		if it.Estimated {
			status = "estimated"
			if it.CreditedOn == "ex" {
				status += " (ex date)"
			}
		}
		if it.Superseded {
			status = "superseded"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\n", it.Date, it.CodNeg, it.Type, it.Quantity, it.UnitValue, it.Gross, it.Withholding, it.Net, status)
	}
	tw.Flush()
	if len(res.Groups) > 0 {
		fmt.Fprintf(a.stdout, "\nby %s:\n", res.By)
		tw = tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "KEY\tITEMS\tGROSS\tIRRF\tNET\tESTIMATED\tRECORDED")
		for _, g := range res.Groups {
			fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\t%s\t%s\n", g.Key, g.Items, g.Gross, g.Withholding, g.Net, g.Estimated, g.Recorded)
		}
		tw.Flush()
	}
	fmt.Fprintf(a.stdout, "gross %s · IRRF %s · net %s (estimated %s, recorded %s) · %d item(s)\n", res.TotalGross, res.TotalWithholding, res.TotalNet, res.TotalEstimated, res.TotalRecorded, len(res.Items))
	fmt.Fprintln(a.stdout, "dividends/FII income gross; JCP net of IRRF only; estimates come from confirmed events × position on the com date; not a tax computation (ADR-0002)")
	for _, w := range res.Warnings {
		fmt.Fprintln(a.stdout, "warning:", w)
	}
	return 0
}

func (a *app) portfolioPerformance(ctx context.Context, pf *portfolio.Service, args []string) int {
	fs := a.flags("portfolio performance")
	name := fs.String("portfolio", "", "portfolio name")
	from := fs.String("from", "", "first date (default: first movement)")
	to := fs.String("to", "", "last date (default: last observation in the base)")
	bench := fs.String("benchmark", "", "CDI | SELIC | ticker in the base (BOVA11 ≈ Ibovespa); empty = none")
	real := fs.Bool("real", false, "deflate the TWR by the IPCA (whole months)")
	rolling := fs.Bool("rolling", false, "print the daily rows (value, flow, return, index, drawdown)")
	cashMode := fs.String("cash-mode", portfolio.CashModeImplicit, "implicit (positions + cash, implicit deposits as flows) | none (assets only)")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	p := portfolio.PerformanceParams{Portfolio: *name, Benchmark: *bench, Real: *real, Rolling: *rolling, CashMode: *cashMode}
	var err error
	if p.From, err = optDate(*from); err != nil {
		return a.fail(err)
	}
	if p.To, err = optDate(*to); err != nil {
		return a.fail(err)
	}
	res, err := pf.Performance(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		if !*rolling {
			return a.fail(fmt.Errorf("--csv for performance needs --rolling (the summary is a single record; use --json)"))
		}
		return a.writeCSV(csvout.Performance(res.Rolling))
	}
	s := res.Summary
	fmt.Fprintf(a.stdout, "portfolio %s · %s → %s (base %s) · %d trading days · cash mode %s · revision %d\n", res.Portfolio.Name, res.From, res.To, res.BaseDate, res.Observations, res.CashMode, res.Revision)
	fmt.Fprintf(a.stdout, "value         %s → %s\n", res.StartValue, res.EndValue)
	fmt.Fprintf(a.stdout, "flows         deposits %s (implicit %s) · withdrawals %s", res.Deposits, res.ImplicitDeposits, res.Withdrawals)
	if res.TransfersIn != 0 || res.TransfersOut != 0 {
		fmt.Fprintf(a.stdout, " · in kind +%s −%s", res.TransfersIn, res.TransfersOut)
	}
	fmt.Fprintf(a.stdout, " · net %s\n", res.NetFlows)
	fmt.Fprintf(a.stdout, "result        %s = realized %s + income %s + unrealized %s\n", res.Result.Total, res.Result.Realized, res.Result.Income, res.Result.Unrealized)
	fmt.Fprintf(a.stdout, "TWR           %+.2f%%   CAGR %+.2f%% a.a.\n", res.TWR*100, s.CAGR*100)
	if res.MWR != nil {
		fmt.Fprintf(a.stdout, "MWR (XIRR)    %+.2f%% a.a.\n", *res.MWR*100)
	} else {
		fmt.Fprintf(a.stdout, "MWR (XIRR)    n/a — %s\n", res.MWRNote)
	}
	fmt.Fprintf(a.stdout, "volatility    %.2f%% a.a. · max drawdown %.2f%% (%s → %s) · best/worst day %+.2f%% / %+.2f%%\n", s.Volatility*100, s.MaxDrawdown*100, s.MaxDrawdownPeak, s.MaxDrawdownLow, s.BestDay*100, s.WorstDay*100)
	if b := res.Benchmark; b != nil {
		fmt.Fprintf(a.stdout, "vs %-10s %+.2f%% (portfolio) vs %+.2f%% · excess %+.2f pp · relative %+.2f%% · %d common dates %s → %s", b.Benchmark.Name, b.Asset.Summary.TotalReturn*100, b.Benchmark.Summary.TotalReturn*100, b.ExcessReturn*100, b.RelativeReturn*100, b.Observations, b.From, b.To)
		if b.Benchmark.Kind != "rate_index" {
			fmt.Fprintf(a.stdout, " · beta %.2f · correlation %.2f", b.Beta, b.Correlation)
		}
		fmt.Fprintln(a.stdout)
		if b.Benchmark.Describes != "" {
			fmt.Fprintf(a.stdout, "              benchmark: %s\n", b.Benchmark.Describes)
		}
	}
	if r := res.Real; r != nil {
		fmt.Fprintf(a.stdout, "real          nominal %+.2f%% · %s %+.2f%% over %d whole month(s) %s → %s · real %+.2f%% (CAGR %+.2f%% a.a.)", r.NominalTotalReturn*100, r.Inflation.Series, r.Inflation.Accumulated*100, r.Inflation.Months, ym(r.Inflation.FromMonth), ym(r.Inflation.ToMonth), r.RealTotalReturn*100, r.RealCAGR*100)
		if r.Clipped {
			fmt.Fprintf(a.stdout, " · CLIPPED: %s", r.ClipReason)
		}
		fmt.Fprintln(a.stdout)
	}
	if *rolling {
		tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "DATE\tMARKET\tCASH\tVALUE\tFLOW\tRET\tINDEX\tDD")
		for _, r := range res.Rolling {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%.6f\t%.2f%%\n", r.Date, r.MarketValue, r.Cash, r.Value, r.Flow, pct(r.Return), r.Index, r.Drawdown*100)
		}
		tw.Flush()
	}
	fmt.Fprintln(a.stdout, "TWR: flows at the start of the day; MWR: annual XIRR; cash at 0%; estimated income and implicit deposits declared; not a recommendation (ADR-0001), not a tax computation (ADR-0002)")
	for _, w := range res.Warnings {
		fmt.Fprintln(a.stdout, "warning:", w)
	}
	return 0
}

func (a *app) printClasses(items []portfolio.AssetClass) {
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TICKER\tISIN\tCLASS\tSOURCE\tTOKENS\tBDIS\tRULE")
	for _, c := range items {
		rule := c.Rule
		if c.Source == portfolio.ClassSourceOverride {
			rule = fmt.Sprintf("override (rule says %s)", c.RuleClass)
			if c.Note != "" {
				rule += ": " + c.Note
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", c.CodNeg, c.ISIN, c.Class, c.Source, strings.Join(c.Tokens, " "), strings.Join(c.BDIs, " "), rule)
	}
	tw.Flush()
}

func (a *app) portfolioSales(ctx context.Context, pf *portfolio.Service, args []string) int {
	fs := a.flags("portfolio sales")
	name := fs.String("portfolio", "", "portfolio name")
	year := fs.Int("year", 0, "calendar year (alternative to --from/--to)")
	from := fs.String("from", "", "first trade date")
	to := fs.String("to", "", "last trade date (default: last observation in the base)")
	if _, ok := a.parse(fs, args); !ok {
		return 2
	}
	p := portfolio.SalesParams{Portfolio: *name, Year: *year}
	var err error
	if p.From, err = optDate(*from); err != nil {
		return a.fail(err)
	}
	if p.To, err = optDate(*to); err != nil {
		return a.fail(err)
	}
	res, err := pf.Sales(ctx, p)
	if err != nil {
		return a.fail(err)
	}
	if a.json {
		a.emit(res)
		return 0
	}
	if a.csv {
		return a.writeCSV(csvout.Sales(res.Items))
	}
	fmt.Fprintf(a.stdout, "portfolio %s · sales %s → %s · revision %d\n", res.Portfolio.Name, res.From, res.To, res.Revision)
	tw := tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "DATE\tTICKER\tCLASS\tTYPE\tQTY\tPRICE\tGROSS\tFEES\tNET\tCOST\tRESULT")
	for _, it := range res.Items {
		qty := strconv.FormatInt(it.Quantity, 10)
		if it.Type == portfolio.TypeFractionSale {
			qty = it.FractionQty
		}
		cls := it.Class
		if it.ClassSource == portfolio.ClassSourceOverride {
			cls += "*"
		}
		fees := it.Fees.String()
		if !it.FeesInformed {
			fees += "?"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", it.Date, it.CodNeg, cls, it.Type, qty, cents(it.Price), it.Gross, fees, it.Net, it.Cost, it.Result)
	}
	tw.Flush()
	if len(res.Months) > 0 {
		fmt.Fprintln(a.stdout, "\nby month and class:")
		tw = tabwriter.NewWriter(a.stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "MONTH\tCLASS\tSALES\tGROSS\tFEES\tNET\tCOST\tRESULT")
		for _, m := range res.Months {
			for _, g := range m.Classes {
				fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\n", m.Month, g.Class, g.Sales, g.Gross, g.Fees, g.Net, g.Cost, g.Result)
			}
			if len(m.Classes) > 1 {
				fmt.Fprintf(tw, "%s\t(all)\t%d\t%s\t%s\t%s\t%s\t%s\n", m.Month, m.Sales, m.Gross, m.Fees, m.Net, m.Cost, m.Result)
			}
		}
		tw.Flush()
	}
	fmt.Fprintf(a.stdout, "total: %d sale(s) · gross %s · fees %s · net %s · cost %s · result %s\n", len(res.Items), res.TotalGross, res.TotalFees, res.TotalNet, res.TotalCost, res.TotalResult)
	fmt.Fprintln(a.stdout, "* = class fixed by you; ? = fees not informed (never estimated). Input for your own tax work, not a tax computation (ADR-0002)")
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
		return a.writeCSV(csvout.Statement(res.Entries))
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
