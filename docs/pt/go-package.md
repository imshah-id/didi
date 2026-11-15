# Pacote Go (`pkg/didi`)

**Idioma:** Português · [English](../en/go-package.md)

O pacote `github.com/phbpx/didi/pkg/didi` permite usar o núcleo do Didi dentro do seu próprio programa Go, no mesmo processo, sem subir servidor nem chamar o binário. Ele oferece as mesmas operações e os mesmos tipos de resultado da linha de comando, do servidor MCP e da API HTTP. Esta página é para quem escreve em Go; para outras linguagens, use a [API HTTP](http-api.md).

## Para que serve

- **Base de mercado: somente leitura.** Cotações, eventos corporativos, indicadores, sinais, triagem, benchmarks e retorno real podem ser consultados. Importar arquivos, atualizar eventos e resolver conflitos continua sendo trabalho da [linha de comando](cli.md).
- **Carteira: leitura e escrita.** Um programa no mesmo processo pode registrar, cancelar e importar movimentos, além de consultar posições, proventos e desempenho.

Como em todo o Didi, o pacote devolve fatos e estatísticas derivadas, com as ressalvas no campo `Notes` de cada resultado. Ele não recomenda nada ([ADR-0001](../design/adr/0001-recomendacoes.md)).

## Instalação

```sh
go get github.com/phbpx/didi
```

```go
import "github.com/phbpx/didi/pkg/didi"
```

O pacote acompanha a versão semântica do módulo a partir da v0.4.0; mudanças incompatíveis sobem a versão maior. Importe apenas `pkg/didi`: os pacotes em `internal/` não são API pública, e todos os tipos necessários são reexportados.

## Abrir e fechar

```go
c, err := didi.Open("")
if err != nil {
	return err
}
defer c.Close()
```

`Open(dir)` abre um diretório de dados e devolve um `*Client`. O diretório é resolvido nesta ordem:

1. o argumento `dir`, se não for vazio;
2. a variável de ambiente `DIDI_HOME`;
3. `~/.didi`.

Ao abrir, o esquema do banco de dados é migrado se necessário, como a linha de comando faz. `Close()` libera o banco. `Dir()` informa o diretório em uso.

Todos os métodos de consulta recebem um `context.Context` e devolvem um ponteiro para o resultado e um `error`.

## Tipos básicos

| Tipo | O que é |
|---|---|
| `Date` | Um dia do calendário, com os campos `Year`, `Month` e `Day`. O valor zero significa "não definido" (use `IsZero()`); em parâmetros, uma data zero deixa o limite aberto ou usa o padrão. `String()` devolve `YYYY-MM-DD`. Crie com `ParseDate`. |
| `Cents` | Um valor em dinheiro com exatamente duas casas, guardado como inteiro de centavos: `didi.Cents(3650)` é 36,50. `String()` devolve `"36.50"`. A moeda vem em campo separado. |

Estatísticas derivadas (retornos, volatilidade, razões) são `float64` em fração: `0.0812` é 8,12%. Campos ponteiro (`*float64`, `*Cents`, `*string`) são `nil` quando o valor não existe, por exemplo uma média móvel antes de a janela se completar.

## Tipos exportados

Os tipos do pacote são aliases dos tipos internos, de modo que você nunca precisa importar `internal/`. Os campos e suas etiquetas JSON são os mesmos descritos em [API HTTP](http-api.md). Alguns tipos aninhados (por exemplo, o das posições encerradas em `PositionsResult.Closed`) não têm alias próprio: acesse-os pelos campos, com inferência de tipo.

| Área | Tipos |
|---|---|
| Básicos | `Date`, `Cents` |
| Instrumentos e cotações | `InstrumentFilter`, `Instrument`, `Observation`, `SearchParams`, `SearchResult`, `HistoryParams`, `HistoryPage`, `LatestResult`, `CoverageParams`, `CoverageResult`, `ImportsParams`, `ImportsResult`, `Status` |
| Eventos e série ajustada | `Event`, `EventsParams`, `EventsResult`, `EventsCoverage`, `AdjustParams`, `AdjustedPage`, `AdjustedRow` |
| Indicadores | `IndicatorParams`, `IndicatorsResult`, `Summary`, `RollingRow` |
| Sinais | `SignalsParams`, `SignalsResult`, `Signal` |
| Triagem | `ScreenParams`, `ScreenResult`, `ScreenCriterion`, `ScreenOrder`, `ScreenRow`, `ScreenUniverse`, `ScreenNotEvaluated` |
| Benchmarks e retorno real | `CompareParams`, `Comparison`, `SeriesCoverage`, `RealParams`, `RealReturn` |
| Carteira: livro | `Portfolio`, `PortfoliosResult`, `PortfolioSummary`, `Movement`, `NewMovement`, `MovementsParams`, `MovementsResult`, `ImportParams`, `CSVImportResult` |
| Carteira: derivados | `PositionsParams`, `PositionsResult`, `Position`, `StatementParams`, `StatementResult`, `IncomeParams`, `IncomeResult`, `IncomeItem`, `PerformanceParams`, `PerformanceResult`, `PerformanceRow`, `Flow`, `SalesParams`, `SalesResult`, `SaleItem`, `SalesMonth`, `SalesGroup`, `AssetClass`, `ClassesResult` |

Os filtros de instrumento usam os nomes dos campos do arquivo da B3: `CodNeg` (ticker), `TpMerc` (tipo de mercado, por exemplo `"010"` = à vista) e `CodBDI` (código BDI, por exemplo `"02"` = lote padrão).

### Constantes

| Grupo | Constantes | Valores |
|---|---|---|
| Tipos de movimento | `MovementBuy`, `MovementSell`, `MovementSubscription`, `MovementTransferIn`, `MovementTransferOut`, `MovementFractionSale`, `MovementIncomeReceived`, `MovementDeposit`, `MovementWithdrawal` | `compra`, `venda`, `subscricao`, `transferencia_entrada`, `transferencia_saida`, `venda_fracao`, `provento_recebido`, `aporte`, `retirada` |
| Modo de caixa do desempenho | `CashModeImplicit`, `CashModeNone` | `implicit`, `none` |
| Formato de importação | `ImportFormatDidi`, `ImportFormatB3` | `didi`, `b3` |
| Classes de ativo | `ClassAcao`, `ClassUnit`, `ClassBDR`, `ClassFII`, `ClassFiagro`, `ClassETF`, `ClassCota`, `ClassDireito`, `ClassRecibo`, `ClassBonus`, `ClassUnknown` | `acao`, `unit`, `bdr`, `fii`, `fiagro`, `etf`, `cota`, `direito`, `recibo`, `bonus`, `desconhecida` |

## Funções

| Assinatura | Descrição |
|---|---|
| `func Open(dir string) (*Client, error)` | Abre o diretório de dados (`""` = `$DIDI_HOME` ou `~/.didi`). |
| `func ParseDate(s string) (Date, error)` | Lê uma data em `YYYY-MM-DD` ou `AAAAMMDD`. |
| `func ParseScreenCriterion(text string) (ScreenCriterion, error)` | Lê um critério de triagem como `"return_252d>=0.05"`: um sinal, um operador (`>=`, `<=`, `>`, `<`, `=`) e um número. Valida o nome do sinal. |
| `func ParseScreenOrder(text string) (*ScreenOrder, error)` | Lê `"sinal:asc"` ou `"sinal:desc"`. Texto vazio devolve `nil`, que significa ordem alfabética por ticker. |

## Métodos de `Client`: leitura

### Base e instrumentos

| Assinatura | Descrição |
|---|---|
| `func (c *Client) Close() error` | Libera o banco de dados. |
| `func (c *Client) Dir() string` | Diretório de dados em uso. |
| `func (c *Client) Revision(ctx context.Context) (int64, error)` | Revisão atual da base: o contador que sobe a cada alteração. |
| `func (c *Client) Status(ctx context.Context) (*Status, error)` | Resumo da base: cobertura, defasagem, importações, conflitos abertos. |
| `func (c *Client) SearchInstruments(ctx context.Context, p SearchParams) (*SearchResult, error)` | Procura instrumentos por ticker (prefixo), nome (trecho) ou ISIN exato; com `GroupBy`, agrega. |
| `func (c *Client) History(ctx context.Context, p HistoryParams) (*HistoryPage, error)` | Série diária bruta (preços nominais), paginada. |
| `func (c *Client) Latest(ctx context.Context, codnegs []string, f InstrumentFilter) (*LatestResult, error)` | Última observação de cada ticker; os ausentes vêm em `NotFound`. |
| `func (c *Client) Coverage(ctx context.Context, p CoverageParams) (*CoverageResult, error)` | O que a base de cotações contém, por ano ou mês. |
| `func (c *Client) Imports(ctx context.Context, p ImportsParams) (*ImportsResult, error)` | Histórico de importações. |

### Eventos e série ajustada

| Assinatura | Descrição |
|---|---|
| `func (c *Client) Events(ctx context.Context, p EventsParams) (*EventsResult, error)` | Lista eventos corporativos por ticker ou ISIN; por padrão, confirmados e propostos. |
| `func (c *Client) EventsCoverage(ctx context.Context) (*EventsCoverage, error)` | O que a base de eventos contém, incluindo as lacunas conhecidas (`KnownGaps`). |
| `func (c *Client) Adjusted(ctx context.Context, p AdjustParams) (*AdjustedPage, error)` | Série ajustada por eventos, paginada; `Mode` é `"all"` (padrão) ou `"stock"`. |

### Análise

| Assinatura | Descrição |
|---|---|
| `func (c *Client) Indicators(ctx context.Context, p IndicatorParams) (*IndicatorsResult, error)` | Retorno, CAGR, volatilidade, drawdown e médias móveis; com `Rolling`, as linhas diárias. |
| `func (c *Client) Signals(ctx context.Context, p SignalsParams) (*SignalsResult, error)` | Condições factuais e datadas de um instrumento. |
| `func (c *Client) Screen(ctx context.Context, p ScreenParams) (*ScreenResult, error)` | Instrumentos cujos sinais satisfazem os critérios de quem chama; declara o universo e conta os não avaliados. Não seleciona nem recomenda. |
| `func (c *Client) Compare(ctx context.Context, p CompareParams) (*Comparison, error)` | Instrumento contra benchmark (`CDI`, `SELIC` ou um ticker como `BOVA11`) nas datas em comum. |
| `func (c *Client) RatesCoverage(ctx context.Context) ([]SeriesCoverage, error)` | Séries de referência (CDI, SELIC, IPCA) presentes na base. |
| `func (c *Client) RealReturn(ctx context.Context, p RealParams) (*RealReturn, error)` | Retorno nominal deflacionado pelo IPCA em meses inteiros, recortado ao último mês publicado. |

`Screen` guarda em memória os sinais calculados para uma revisão e um dia; triagens seguintes no mesmo `Client` reaproveitam esse trabalho.

### Carteira

| Assinatura | Descrição |
|---|---|
| `func (c *Client) PortfolioSummary(ctx context.Context) (*PortfolioSummary, error)` | Contagens e datas do livro (carteiras, movimentos); nunca valores. |
| `func (c *Client) Portfolios(ctx context.Context) (*PortfoliosResult, error)` | Lista as carteiras. |
| `func (c *Client) Movements(ctx context.Context, p MovementsParams) (*MovementsResult, error)` | Movimentos como foram registrados; `All` inclui os cancelados. |
| `func (c *Client) PortfolioPositions(ctx context.Context, p PositionsParams) (*PositionsResult, error)` | Posições, custo médio, valor de mercado e caixa em uma data. |
| `func (c *Client) PortfolioStatement(ctx context.Context, p StatementParams) (*StatementResult, error)` | Extrato cronológico com saldo de caixa corrente. |
| `func (c *Client) PortfolioIncome(ctx context.Context, p IncomeParams) (*IncomeResult, error)` | Proventos estimados e registrados. |
| `func (c *Client) PortfolioPerformance(ctx context.Context, p PerformanceParams) (*PerformanceResult, error)` | TWR, MWR, risco e componentes do resultado; opcionalmente contra benchmark e deflacionado pelo IPCA. |
| `func (c *Client) PortfolioSales(ctx context.Context, p SalesParams) (*SalesResult, error)` | Vendas por mês e classe, com resultado realizado. Insumo para trabalho fiscal, não apuração de imposto. |
| `func (c *Client) PortfolioClasses(ctx context.Context, portfolioName string) (*ClassesResult, error)` | Classe de cada ISIN do livro, por regra ou correção. |
| `func (c *Client) AssetClassOf(ctx context.Context, tickerOrISIN string) (*AssetClass, error)` | Classe de um instrumento. |

Nos parâmetros da carteira, o campo `Portfolio` vazio significa a carteira `principal`.

## Métodos de `Client`: escrita

Só a carteira pode ser escrita por este pacote. Estes métodos alteram a base; uma alteração efetiva sobe a revisão.

| Assinatura | Descrição |
|---|---|
| `func (c *Client) CreatePortfolio(ctx context.Context, name, description string) (*Portfolio, error)` | Cria uma carteira com nome. A carteira `principal` é criada sozinha no primeiro uso. |
| `func (c *Client) AddMovement(ctx context.Context, n NewMovement) (*Movement, error)` | Registra um movimento. O livro inteiro é recalculado dentro da transação: um movimento que o quebraria (venda acima da posição, em qualquer data) é recusado e nada é gravado. |
| `func (c *Client) CancelMovement(ctx context.Context, id int64, reason string) error` | Cancela um movimento, com motivo. Nada é apagado. |
| `func (c *Client) ImportPortfolio(ctx context.Context, p ImportParams) (*CSVImportResult, error)` | Importa movimentos de um CSV no formato Didi ou de um extrato da Área do Investidor da B3 (`ImportFormatB3`; Negociação ou Movimentação, reconhecidos pelo cabeçalho). Atômico; reimportar o mesmo arquivo não duplica nada. |
| `func (c *Client) ImportPortfolioCSV(ctx context.Context, portfolioName, path, reason string) (*CSVImportResult, error)` | Atalho para importar um CSV no formato Didi. |
| `func (c *Client) SetAssetClass(ctx context.Context, tickerOrISIN, class, note string) (*AssetClass, error)` | Fixa a classe de um instrumento. |
| `func (c *Client) UnsetAssetClass(ctx context.Context, tickerOrISIN string) (*AssetClass, error)` | Remove a correção e devolve a classe que a regra dá. |

Em `NewMovement`, identifique o papel por `ISIN` ou por `CodNeg` (o ticker é convertido no ISIN que ele tinha na base na data do negócio). Um trecho que registra uma compra e lê as posições:

```go
date, err := didi.ParseDate("2024-03-05")
if err != nil {
	log.Fatal(err)
}

// 100 PETR4 a R$ 36,50, com R$ 4,90 de taxas. Cents conta centavos.
m, err := c.AddMovement(ctx, didi.NewMovement{
	Type:      didi.MovementBuy,
	TradeDate: date,
	CodNeg:    "PETR4",
	Quantity:  100,
	Price:     didi.Cents(3650),
	Fees:      didi.Cents(490),
})
if err != nil {
	log.Fatal(err) // nada foi gravado
}
fmt.Printf("movimento #%d registrado\n", m.ID)

pos, err := c.PortfolioPositions(ctx, didi.PositionsParams{})
switch {
case errors.Is(err, didi.ErrNoPortfolio):
	log.Fatal("carteira inexistente")
case err != nil:
	log.Fatal(err)
}
for _, p := range pos.Positions {
	fmt.Printf("%s  %d un.  custo %s  preço médio %s\n", p.CodNeg, p.Quantity, p.Cost, p.AveragePrice)
}
for _, w := range pos.Warnings {
	fmt.Println("aviso:", w)
}
```

Os resultados da carteira declaram estimativas e premissas (`Estimated`, `Implicit`, `FeesInformed`, `StaleDays`, `Warnings`). Se o seu programa mostra esses números a alguém, mostre também essas marcas. O modelo está em [Carteira](portfolio.md).

## Paginação

`SearchInstruments`, `History`, `Adjusted` e `Screen` devolvem `NextCursor`. Enquanto ele não for vazio, repita a chamada com os mesmos parâmetros e `Cursor` igual ao valor recebido. `Events` pagina com `AfterID`/`NextAfterID` e `Imports`, com `BeforeID`/`NextBeforeID`.

Um cursor vale para a revisão em que foi emitido. Se a base mudar no meio da paginação, a chamada seguinte devolve `ErrRevisionChanged`: recomece do início.

| Método | Padrão de `Limit` | Teto |
|---|---|---|
| `SearchInstruments`, `Imports` | 50 | 500 |
| `History`, `Adjusted` | 500 | 5000 |
| `Events` | 200 | 5000 |
| `Screen` | 25 | 100 |

## Erros que vale tratar

Compare com `errors.Is`.

| Erro | Significado | O que fazer |
|---|---|---|
| `ErrRevisionChanged` | A base mudou desde que o cursor foi emitido. | Recomeçar a consulta sem cursor. |
| `ErrBadCursor` | O cursor é inválido. | Corrigir a chamada. |
| `ErrAmbiguous` | O ticker corresponde a mais de uma série. | Informar `CodBDI`. |
| `ErrNoData` | Não há observações na janela pedida. | Conferir a cobertura (`Coverage`). |
| `ErrUnadjustable` | Com `Strict`, a série tem trechos que não podem ser ajustados. A página devolvida junto com o erro lista os trechos em `Unadjustable`. | Chamar sem `Strict` ou tratar os trechos. |
| `ErrNoPortfolio` | Não existe carteira com esse nome. | Criar a carteira ou corrigir o nome. |
| `ErrNoMovements` | A carteira não tem movimentos ativos. | Tratar como carteira vazia. |
| `ErrNoBenchmarkDates` | Menos de duas datas em comum entre o ativo e o benchmark. | Ampliar a janela ou conferir a cobertura do benchmark. |
| `ErrNoInflation` | Falta a série de inflação necessária ao retorno real. | Atualizar as séries com `didi rates update`. |

Um ticker que não está na base não é sempre um erro: `History` e `Adjusted` devolvem a página com `Instruments` vazio, e `Latest` lista o ticker em `NotFound`. Já `Indicators`, `Signals`, `Compare` e `RealReturn` devolvem erro. Antes de concluir que um dado não existe, consulte `Coverage` e `EventsCoverage`: a base só contém o que foi importado.

## Exemplo: série ajustada e indicadores

O programa abre a base, percorre a série ajustada de um ticker página a página e calcula os indicadores da mesma janela.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/phbpx/didi/pkg/didi"
)

func main() {
	ctx := context.Background()

	c, err := didi.Open("") // "" = $DIDI_HOME ou ~/.didi
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	from, err := didi.ParseDate("2024-01-01")
	if err != nil {
		log.Fatal(err)
	}

	// Série ajustada por eventos, uma página por vez.
	p := didi.AdjustParams{CodNeg: "PETR4", CodBDI: "02", From: from, Limit: 1000}
	for {
		page, err := c.Adjusted(ctx, p)
		if errors.Is(err, didi.ErrRevisionChanged) {
			log.Fatal("a base mudou durante a paginação; recomece a consulta")
		}
		if err != nil {
			log.Fatal(err)
		}
		if len(page.Instruments) == 0 {
			log.Fatalf("%s não está na base (revisão %d)", p.CodNeg, page.Revision)
		}
		for _, row := range page.Items {
			if !row.Adjustable {
				fmt.Printf("%s  fechamento %s  (trecho não ajustável)\n", row.TradeDate, row.Close)
				continue
			}
			fmt.Printf("%s  fechamento %s  ajustado %s  fator %s\n", row.TradeDate, row.Close, *row.AdjClose, row.Factor)
		}
		if page.NextCursor == "" {
			fmt.Printf("%d evento(s) aplicado(s), revisão %d\n", len(page.EventsUsed), page.Revision)
			break
		}
		p.Cursor = page.NextCursor
	}

	// Indicadores sobre a mesma janela (fonte ajustada por padrão).
	ind, err := c.Indicators(ctx, didi.IndicatorParams{CodNeg: "PETR4", CodBDI: "02", From: from})
	switch {
	case errors.Is(err, didi.ErrAmbiguous):
		log.Fatal("o ticker tem mais de uma série; informe CodBDI")
	case errors.Is(err, didi.ErrNoData):
		log.Fatal("sem observações na janela pedida")
	case err != nil:
		log.Fatal(err)
	}
	s := ind.Summary
	fmt.Printf("%s → %s: retorno %+.2f%%, CAGR %+.2f%% a.a., volatilidade %.2f%% a.a., drawdown máximo %.2f%%\n",
		s.From, s.To, s.TotalReturn*100, s.CAGR*100, s.Volatility*100, s.MaxDrawdown*100)
	if ind.Clipped {
		fmt.Println("janela recortada:", ind.ClipReason)
	}
	for _, n := range ind.Notes {
		fmt.Println("nota:", n)
	}
}
```

Pontos a observar:

- `row.AdjClose` é um ponteiro: só existe quando `row.Adjustable` é verdadeiro.
- `ind.Clipped` avisa que um trecho anterior da janela não pôde ser ajustado e ficou de fora, e `ClipReason` diz por quê. Uma janela que apenas começa antes da base não conta como recorte: compare `ind.Requested` com `ind.Covered`.
- As notas (`Notes`) dizem o que o número é e o que não é; leve-as até quem lê o resultado.

## Exemplo: triagem

O programa monta dois critérios a partir de texto, pede ordenação por um sinal e imprime as linhas. Os limites usados são apenas ilustração: os critérios são sempre de quem chama, e o Didi não traz nenhum pronto ([PRD-F12](../design/PRD-F12-TRIAGEM.md)).

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/phbpx/didi/pkg/didi"
)

func main() {
	ctx := context.Background()

	c, err := didi.Open("")
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	// Os critérios são seus: os limites abaixo são apenas um exemplo.
	var criteria []didi.ScreenCriterion
	for _, text := range []string{"median_volume_21d>=1000000", "distance_from_52w_high>=-0.10"} {
		crit, err := didi.ParseScreenCriterion(text)
		if err != nil {
			log.Fatal(err)
		}
		criteria = append(criteria, crit)
	}
	order, err := didi.ParseScreenOrder("return_252d:desc")
	if err != nil {
		log.Fatal(err)
	}

	res, err := c.Screen(ctx, didi.ScreenParams{Criteria: criteria, Order: order, Limit: 50})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(res.Summary)
	for _, row := range res.Rows {
		fmt.Printf("%-8s %-14s em %s", row.CodNeg, row.Name, row.AsOf)
		for _, col := range res.Columns {
			if v, ok := row.Signals[col]; ok {
				fmt.Printf("  %s=%.4f (%s)", col, v.Value, v.Unit)
			}
		}
		fmt.Println()
	}
	for _, ne := range res.NotEvaluated {
		fmt.Printf("não avaliados: %d — %s (ex.: %s)\n", ne.Count, ne.Reason, ne.Example)
	}
	if res.NextCursor != "" {
		fmt.Println("há mais linhas; repita a chamada com Cursor =", res.NextCursor)
	}
}
```

Pontos a observar:

- Sem `CodBDI`, `TpMerc` e `MaxStaleDays`, o universo é o lote padrão (`"02"`) do mercado à vista (`"010"`), sem os instrumentos cuja última observação está a mais de 5 dias úteis do último pregão da base. `res.Universe` declara o que foi de fato examinado.
- `res.Summary` é uma frase pronta para repetir a quem lê: o que foi examinado, quantos satisfazem os critérios e quantos não puderam ser avaliados.
- Os instrumentos em `res.NotEvaluated` não satisfazem nem falham os critérios; falta a eles algum sinal necessário.
- Os nomes de sinal aceitos estão listados em [Sinais e triagem](signals-and-screening.md) e na ajuda de `didi screen -h`.

## Veja também

- [API HTTP](http-api.md)
- [Referência da linha de comando](cli.md)
- [Carteira](portfolio.md)
- [Sinais e triagem](signals-and-screening.md)
- [Arquitetura](architecture.md)
