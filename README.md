# <img src="docs/assets/didi-logo.png" alt="Didi" width="240">

Base local de séries históricas da B3 (arquivos COTAHIST) com CLI de
administração e servidor MCP somente-leitura para assistentes.

- Documentos: [PRD](docs/PRD.md) · [Roadmap](docs/ROADMAP.md) · [Backup](docs/BACKUP.md)
- Linguagem: Go, sem CGO. Banco: SQLite em arquivo único.
- Dados: tudo fica em `~/.didi` (ou `$DIDI_HOME`, ou `--data DIR`).

## Instalação

```sh
go install github.com/phbpx/didi/cmd/didi@latest
# ou, no clone:
go build -o didi ./cmd/didi
```

## Uso

```sh
# 1. Baixe manualmente um COTAHIST (diário, mensal ou anual) em b3.com.br
# 2. Importe (TXT ou ZIP; o ZIP não precisa ser extraído)
didi import ~/Downloads/COTAHIST_A2024.ZIP ~/Downloads/COTAHIST_D02032026.ZIP

didi status                        # revisão, cobertura, defasagem em dias úteis, conflitos
didi update                        # importa o que houver de novo em ~/.didi/incoming
didi update --download             # + baixa da B3 os diários que faltam desde a última observação
didi imports                       # histórico de cargas, contagens, revisão
didi coverage [PETR4] [--by month] # o que a base tem
didi search petr [--bdi 02]        # instrumentos por ticker, nome ou ISIN (paginado)
didi search --group-by codbdi      # quantos instrumentos por BDI / especificação
didi query PETR4 --from 2024-01-01 --to 2024-03-31 [--all]
didi latest PETR4 VALE3

didi conflicts [--import 7]        # mesma observação, valores diferentes
didi resolve --import 7 --accept-incoming --reason "B3 republicou o anual"
```

Todos os comandos aceitam `--json`. Os de série (`query`, `adjusted`,
`latest`, `events list`, `indicators --rolling`, `signals`, `screen`) aceitam `--csv`;
`--locale br` troca para `;` e vírgula decimal (Excel/Sheets em português
abrem direto). Na API HTTP, `format=csv[&locale=br]` nas mesmas rotas.

```sh
didi --csv --locale br adjusted PETR4 --from 2024-01-01 --all > petr4.csv
```

### Garantias de carga

- **Atômica**: uma carga que falha no meio não deixa nada na base.
- **Idempotente**: o mesmo arquivo (por SHA-256) é um `noop`; o mesmo conteúdo
  em arquivo diferente é contado como duplicado.
- **Conflito explícito**: valores diferentes para a mesma observação são
  registrados em `conflicts` e o dado existente é mantido até `didi resolve`.
- **Proveniência**: cada cotação aponta para a carga e a linha de origem; o
  arquivo original é copiado para `<data>/originals/`.
- **Revisão**: um contador incrementado a cada carga que altera dados; toda
  resposta informa a revisão, e cursores de paginação são presos a ela.

### Atualização

`didi update [DIR]` importa todo `COTAHIST*.ZIP|TXT` de `DIR` (padrão
`~/.didi/incoming`) que ainda não esteja na base (por SHA-256). Com
`--download`, antes disso ele baixa de
`bvmf.bmfbovespa.com.br/InstDados/SerHist/` o diário de cada dia útil desde a
última observação — e também dos últimos ~10 dias sem observação, para
apanhar arquivos publicados com atraso. Dia útil sem arquivo (feriado, ou
ainda não publicado) é reportado como "não disponível", não como erro.

O download é **opt-in**, sequencial, com pausa entre requisições e
`User-Agent` identificado. A B3 restringe coleta automatizada na página de
cotações históricas; o uso aqui é pessoal e equivalente a baixar manualmente.
Se o intervalo passar de 30 dias úteis (`--max-days`), o comando recusa e
sugere importar um mensal/anual.

### Eventos corporativos e série ajustada

```sh
didi events update                 # índices IPE da CVM (ano atual e anterior) + PDFs novos de Relatório de Proventos
didi events list PETR4             # eventos confirmados e propostos do ticker (ou de um ISIN)
didi events pending                # documentos que o parser não leu (ficam pendentes com motivo) e indisponíveis
didi events detect MGLU3           # propõe desdobramento/grupamento/bonificação a partir de saltos de preço
didi events confirm 12 --reason "AGE de 2024-05-24 aprovou grupamento 10:1" [--factor 1/10]
didi events add --isin BRPETRACNPR6 --type dividendo --com 2024-06-28 --value 0.5 --reason "..."
didi events import-csv rendimentos.csv --reason "Fundos.NET, consulta manual"   # colunas: isin|codneg,type,com_date,[ex_date],[payment_date],value|factor,[note]
didi events coverage               # o que a base de eventos tem, por fonte/tipo/status, e lacunas conhecidas
didi adjusted PETR4 --from 2024-01-01 [--mode stock] [--strict]   # série ajustada (ou: didi query PETR4 --adjusted)
```

Regras: a série bruta nunca muda; só eventos **confirmados** entram no
ajuste; eventos de fonte nunca são editados — uma correção cria um evento
manual e cancela o anterior com ponteiro entre eles; uma reapresentação da
companhia (mesmo ato, versão maior do formulário, sob o mesmo protocolo ou
outro) substitui linha a linha os eventos da versão anterior, que ficam
`cancelado` apontando para a nova; `didi events dedup` aplica as mesmas
regras a uma base carregada antes delas e lista o que sobra para revisão
(`--dry-run` mostra o resultado sem alterar nada; `didi events coverage`
avisa enquanto houver reapresentação em aberto; um par que a regra não
decide se resolve com `didi events cancel` ou, quando os dois proventos
existem, com `didi events distinct ID_A ID_B --reason "..."`);
toda ação manual exige `--reason` e vai para a trilha de auditoria.

Fonte: Portal de Dados Abertos da CVM (índice IPE + PDFs do Formulário de
Proventos), desde out/2022. Eventos sobre ações não têm fonte estruturada:
vêm do detector + confirmação manual. Detalhes e fatos aprendidos em
[docs/PRD-F6-EVENTOS.md](docs/PRD-F6-EVENTOS.md).

### Carteira (F11.1–F11.4)

```sh
didi portfolio add compra PETR4 100 @ 36.50 --date 2024-03-05 --fees 4.90 [--account XP]
didi portfolio add venda  PETR4  50 @ 40.10 --date 2024-09-12
didi portfolio add aporte 5000 --date 2024-03-01            # fluxo explícito (opcional; sem ele o caixa é implícito)
didi portfolio add venda_fracao MGLU3 --event 2675 --value 4.20 --date 2024-06-10
didi portfolio import movimentos.csv [--reason "extrato"]   # date,type,isin|codneg,quantity,price,fees,value,account,note,event_id
didi portfolio import negociacao-2025.xlsx --format b3      # extrato de negociação da Área do Investidor (xlsx ou csv): compra/venda, sem custos
didi portfolio import movimentacao-2025.xlsx --format b3    # extrato de Movimentação: proventos recebidos, transferências, leilão de frações; eventos conciliados com a base
didi portfolio positions [--at 2024-12-30]                  # quantidade, preço médio, custo, último fechamento, valor, resultado, proventos, frações
didi portfolio statement --from 2024-01-01                  # movimentações, eventos aplicados, proventos estimados e fluxos, com o caixa corrente
didi portfolio income --from 2024-01-01 --by type           # proventos estimados e registrados: bruto, IRRF (JCP), líquido
didi portfolio performance --benchmark CDI --real           # TWR, MWR, CAGR, vol, drawdown, resultado por componente; vs CDI/BOVA11; deflacionado pelo IPCA
didi portfolio performance --cash-mode none --rolling       # só os ativos (compras = aportes, vendas e proventos = saídas); linhas diárias
didi portfolio sales --year 2025                            # vendas por mês e classe (ação, FII, ETF...), custo baixado e resultado — insumo, não imposto
didi portfolio classes; didi portfolio class XBIT11 etf     # classe de cada ISIN (regra especi × BDI) e override manual para cotas indeterminadas
didi portfolio cancel 17 --reason "lançado em dobro"        # nada é apagado
didi portfolio create filhos --desc "..."; didi portfolio list   # várias carteiras; "principal" é implícita
```

Rentabilidade: **TWR** encadeia os fatores diários `V_t / (V_{t−1} + F_t)`
com os fluxos externos no início do dia (como o gestor foi, independente de
quando você aportou); **MWR** é a taxa anual (XIRR) que zera aportes,
retiradas e valor final (como o seu dinheiro foi). CAGR, volatilidade e
drawdown saem da série diária de TWR com as convenções de `indicators`;
`--benchmark` e `--real` reaproveitam `compare` e `real`. A resposta declara
a janela efetiva, o modo de caixa, os aportes implícitos, os proventos
estimados e as cotações defasadas.

Vendas e classes: `sales` soma as vendas por mês e por classe de ativo
porque as regras fiscais diferem por classe, mas **não apura imposto**
(não conhece totais entre corretoras, isenções nem compensação). A classe
vem da `especi` e do histórico de BDIs do ISIN (PRD-F11 §10.1); desde que
a B3 pôs FIIs, Fiagros e ETFs lado a lado no BDI 14 (out/2025), uma cota
nova é `cota` (indeterminada) até você fixar com `class`. O extrato B3 não
traz custos: o preço médio fica sem eles até que sejam informados.

Extratos da B3: `--format b3` aceita os dois extratos da Área do Investidor
e distingue pelo cabeçalho. O de **Negociação** vira compras e vendas. O de
**Movimentação** lista tudo o que passou pela custódia, e quase tudo a base
já aplica por outra via, então cada tipo de linha segue uma regra de
conciliação (PRD-F11 §7.4): proventos viram `provento_recebido` e
substituem a estimativa do evento mais próxima em valor (até 7 dias);
desdobros, grupamentos e bonificações são **conferidos** contra os eventos
da base (confirmado, proposto ou ausente) em vez de lançados; leilão de
fração vira `venda_fracao` da fração pendente; transferências entre
corretoras se anulam em par; liquidações são puladas (vêm do extrato de
Negociação com a data certa; `--with-trades` as lança na data de
liquidação); Tesouro, renda fixa, subscrições e empréstimos são listados e
pulados. Nada é estimado e nada é lançado duas vezes.

As movimentações que você registra são os únicos fatos; posição, preço
médio, caixa e resultados são **derivados a cada consulta** a partir dos
preços e dos eventos **confirmados** da base (desdobramento, grupamento e
bonificação aplicados na data ex, com fração pendente até a venda em
leilão; proventos estimados × posição na data-com, JCP líquido do IRRF da
data de pagamento). O caixa é **implícito**: compra sem saldo gera um
aporte implícito declarado. Toda escrita replica o livro inteiro: venda
acima da posição, em qualquer data, é rejeitada e nada entra. Custos nunca
são estimados; o preço médio é o da carteira, não o fiscal, a menos que a
carteira seja o CPF inteiro. O Didi **não apura imposto**. Decisões em
[docs/adr/0002-carteira-custo-caixa-imposto.md](docs/adr/0002-carteira-custo-caixa-imposto.md);
PRD em [docs/PRD-F11-CARTEIRA.md](docs/PRD-F11-CARTEIRA.md).

### Indicadores e integração (F7)

```sh
didi indicators PETR4 --from 2023-01-01            # retorno total, CAGR, volatilidade, drawdown, máx/mín, melhor/pior dia
didi indicators PETR4 --source raw                 # sobre a série bruta (default: ajustada, modo all)
didi indicators PETR4 --rolling --windows 21,50    # linhas diárias com SMA/EMA, vol móvel, drawdown
didi serve                                         # API JSON somente leitura em http://127.0.0.1:8777/v1
didi signals PETR4                                 # condições factuais datadas: distância das médias e das máx/mín de 52 s,
                                                   # drawdown do topo, yield 12 m, próximos pagamentos — sem juízo (ADR-0001)
didi screen --where 'trailing_yield_12m>=X' --where 'median_volume_21d>=Y' --order trailing_yield_12m:desc
                                                   # triagem: papéis que satisfazem os SEUS critérios (um sinal por comparação, unidos por E;
                                                   # sem --order, ordem alfabética); mostra universo e não avaliados — sem listas prontas (ADR-0001 2-A)
didi rates update                                  # CDI (e SELIC/IPCA com --series) do Banco Central, para benchmarks
didi compare PETR4 --benchmark BOVA11|CDI          # ativo vs benchmark nas datas comuns: retornos, excesso, beta, correlação
didi real PETR4 --from 2023-01-01                  # retorno nominal vs real (deflacionado pelo IPCA em meses inteiros)
```

Benchmarks: **CDI/SELIC** como índice acumulado das taxas diárias do Banco
Central (SGS, dados abertos); **índices de mercado por ETF da própria base**
(BOVA11 ≈ Ibovespa, SMAL11, IVVB11) — proxies, declarados como tais. O site
da B3 não é consultado. PRD em [docs/PRD-F9-BENCHMARK.md](docs/PRD-F9-BENCHMARK.md).

Três portas sobre o mesmo núcleo, com os mesmos contratos:

| Porta | Para quem | Como |
| --- | --- | --- |
| MCP (`didi mcp`) | assistentes | 16 tools, inclusive `get_indicators` e `get_portfolio_*` (`--no-portfolio` esconde a carteira) |
| HTTP (`didi serve`) | outro processo/linguagem | `GET /v1/{status,instruments,history,adjusted,latest,coverage,events,imports,indicators,signals,screen,compare,rates,real}` e `GET /v1/portfolio/{positions,performance,income,statement,sales,classes,movements}` (`--no-portfolio` esconde); `GET /v1` lista parâmetros; cabeçalho `X-Didi-Revision`; só loopback (`--allow-remote` para expor, sem autenticação — avisa que a carteira vai junto) |
| Go (`pkg/didi`) | a plataforma no mesmo processo | `c, _ := didi.Open(""); c.Indicators(ctx, didi.IndicatorParams{CodNeg: "PETR4"})`; triagem com `c.Screen(ctx, didi.ScreenParams{...})`; carteira com leitura **e escrita** (`AddMovement`, `ImportPortfolio`, `PortfolioSales`, `SetAssetClass`...) |

Indicadores são **estatísticas derivadas** (float64, nunca persistidas) sobre a
série escolhida; a resposta declara `source`, `covered` (recorte efetivamente
usado), `events_used` e `revision`. Com `source=adjusted` e `mode=all`, o
retorno total aproxima preço + proventos brutos sem reinvestimento — não é
retorno total líquido. PRD em [docs/PRD-F7-INTEGRACAO.md](docs/PRD-F7-INTEGRACAO.md).

O Didi **não recomenda** comprar, vender ou manter: expõe fatos e estatísticas
derivadas; o juízo fica com a pessoa ou com a plataforma, fora deste módulo.
As tools MCP dizem isso ao assistente. Decisão e razões em
[docs/adr/0001-recomendacoes.md](docs/adr/0001-recomendacoes.md). Pela
mesma lógica, o Didi **não apura imposto**: a carteira (Fase 11) expõe os
insumos (vendas por mês e classe, resultado realizado, preço médio), não o
valor devido — [docs/adr/0002-carteira-custo-caixa-imposto.md](docs/adr/0002-carteira-custo-caixa-imposto.md).

### Particularidades da fonte já tratadas

- `TOTREG` do trailer: nos anuais 2025+ conta só registros `01`; nos anuais
  anteriores e nos diários conta todas as linhas. Ambos são aceitos.
- Linhas isoladas em UTF-8 dentro de um arquivo Latin-1 (visto em `A2026`)
  são transcodificadas quando têm exatamente 245 caracteres.
- O anual do ano corrente (`A2026`) existe e é atualizado; mensais e diários
  do mesmo ano viram duplicatas ao serem importados por cima.

### Desempenho de referência (Apple Silicon, 08/11/2026)

Anual de ~3,4 M registros: ~10 s, ~44 MB de RSS. Seis anuais + dez mensais +
quatro diários → 1.855.069 observações, 224 MB de SQLite. Série de cinco anos
de um ticker em ~10 ms.

### Escopo do MVP

Somente mercado à vista (`TPMERC = 010`), todos os códigos BDI (ações, units,
FIIs, ETFs, BDRs, fracionário). Outros mercados são contados como "fora do
escopo" e não persistidos.

## MCP

O servidor fala stdio e expõe dezesseis tools somente-leitura:
`search_instruments`, `get_price_history`, `get_latest_quotes`,
`get_coverage` (com blocos de eventos, séries de referência e contagens da
carteira), `list_imports`, `get_corporate_events`, `get_adjusted_history`,
`get_indicators`, `get_signals`, `screen_signals`, `compare_with_benchmark`, `get_real_return`
e, para a carteira, `get_portfolio_positions`, `get_portfolio_performance`,
`get_portfolio_income`, `get_portfolio_statement` e `get_portfolio_sales`
(vendas por mês e classe: insumo, não imposto). As cinco da carteira
ficam **ligadas por padrão** e carregam aviso próprio (dados registrados por
você, estimativas e aportes implícitos declarados, dado pessoal); `didi mcp
--no-portfolio` as esconde ([ADR-0002](docs/adr/0002-carteira-custo-caixa-imposto.md) D4).

**Claude Code**

```sh
claude mcp add didi -- /caminho/para/didi mcp
```

**Claude Desktop** (`claude_desktop_config.json`)

```json
{
  "mcpServers": {
    "didi": { "command": "/caminho/para/didi", "args": ["mcp"] }
  }
}
```

As descrições das tools carregam os avisos semânticos: preços **nominais, não
ajustados** por proventos/desdobramentos/inflação; moeda (`currency`) e fator
de cotação (`fatcot`) por linha; ausência de linha ≠ zero; "última cotação" =
última **importada**, não última negociada.

## Backup

```sh
didi backup /caminho/para/diretorio/vazio   # VACUUM INTO + cópia dos originais
didi --data /caminho/para/diretorio/vazio coverage   # a cópia é uma base válida
```

Detalhes e restauração em [docs/BACKUP.md](docs/BACKUP.md).

## Desenvolvimento

```sh
go test ./...
DIDI_SAMPLE=~/Downloads/COTAHIST_D02032026.ZIP go test ./internal/cotahist -run RealSample -v
```

O repositório não contém dados da B3; testes usam arquivos sintéticos
(`internal/cotahist/cotahisttest`) e, opcionalmente, um arquivo real apontado
por `DIDI_SAMPLE`.
