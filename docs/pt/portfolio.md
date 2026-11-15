# Carteira

**Idioma:** Português · [English](../en/portfolio.md)

Esta página mostra como registrar suas compras, vendas e proventos no Didi e como ler o que ele calcula a partir disso: posição, preço médio, caixa, proventos, rentabilidade e vendas por mês. É para quem quer acompanhar a própria carteira na própria máquina, sabendo o que é fato registrado e o que é estimativa. O Didi não recomenda operações e não apura imposto.

## O modelo em uma frase

**As movimentações que você registra são os únicos fatos.** Posição, preço médio, caixa e resultados não são gravados em lugar nenhum: são derivados a cada consulta, a partir das suas movimentações, das cotações da base e dos eventos corporativos **confirmados** (veja [Eventos corporativos](events.md)).

Consequências práticas:

- Se você confirmar um desdobramento hoje, a posição de todas as datas passa a refleti-lo, sem você editar nada.
- Uma movimentação nunca é editada nem apagada: para corrigir, você cancela (com motivo) e registra outra.
- Toda escrita reprocessa o livro inteiro. Uma venda acima da posição, em qualquer data, é recusada e nada é gravado; o mesmo vale para uma retirada acima do saldo de caixa.
- Nada é estimado em silêncio. O que for suposição vem declarado na resposta (veja [Premissas declaradas](#premissas-declaradas-que-você-precisa-ler)).

As decisões por trás desse desenho estão no [ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md).

## Antes de começar

A carteira usa as cotações e os eventos da sua base. Importe as cotações primeiro ([Primeiros passos](getting-started.md)): um ticker que não existe na base na data do negócio não pode ser registrado.

## Tipos de movimentação

| Tipo | Quantidade | Custo da posição | Caixa |
| --- | --- | --- | --- |
| `compra` | +q | +(q × preço + custos) | −(q × preço + custos) |
| `venda` | −q | −(q × preço médio); o resultado realizado é q × preço − custos − q × preço médio | +(q × preço − custos) |
| `subscricao` | +q | +(q × preço de emissão + custos) | −(q × preço de emissão + custos) |
| `transferencia_entrada` | +q | + custo informado | não muda |
| `transferencia_saida` | −q | −(q × preço médio) | não muda |
| `venda_fracao` | zera a fração pendente de um evento | −(custo da fração) | + valor creditado |
| `provento_recebido` | não muda | não muda | + valor recebido |
| `aporte` / `retirada` | não muda | não muda | ± valor (fluxo externo) |

Não existem posição vendida, day-trade, aluguel, opções, termo, renda fixa nem moeda estrangeira.

## Registrar movimentações

Toda movimentação exige `--date` (a data do negócio, que não pode ser futura).

```sh
# compra, venda e subscrição: TICKER QUANTIDADE @ PREÇO
didi portfolio add compra PETR4 100 @ 36.50 --date 2024-03-05 --fees 4.90
didi portfolio add venda  PETR4  50 @ 40.10 --date 2024-09-12
didi portfolio add subscricao PETR4 10 @ 30.00 --date 2024-10-01

# transferência de custódia: a de entrada exige o custo de aquisição
didi portfolio add transferencia_entrada VALE3 200 --value 12400.00 --date 2024-02-01
didi portfolio add transferencia_saida VALE3 200 --date 2025-02-01

# leilão da fração deixada por um evento sobre ações (o id é o do evento)
didi portfolio add venda_fracao MGLU3 --event 2675 --value 4.20 --date 2024-06-10

# o que de fato caiu na conta (substitui a estimativa)
didi portfolio add provento_recebido PETR4 --value 21.25 --date 2025-03-20

# fluxo de caixa explícito
didi portfolio add aporte 5000 --date 2024-03-01
didi portfolio add retirada 300 --date 2024-12-20
```

| Flag | Efeito |
| --- | --- |
| `--date` | Data do negócio (obrigatória) |
| `--fees` | Corretagem e emolumentos, como informados na nota (só em compra, venda, subscrição e transferências) |
| `--value` | Valor em dinheiro (`aporte`, `retirada`, `provento_recebido`, `venda_fracao`) ou custo (`transferencia_entrada`) |
| `--event` | Id do evento sobre ações (`venda_fracao`) |
| `--isin` | ISIN no lugar do ticker |
| `--account` | Corretora ou conta, texto livre |
| `--note` | Observação livre |
| `--reason` | Nota para a trilha de auditoria |
| `--portfolio` | Nome da carteira (padrão `principal`) |

Sobre a identificação do papel:

- O ticker é resolvido para o **ISIN** (código internacional do papel) que ele tinha na base na data do negócio, e a posição é agrupada por ISIN. Uma troca de ticker não parte a posição.
- Um ticker do mercado fracionário (`PETR4F`) que não existe na base é resolvido pelo ticker do lote padrão (`PETR4`).
- Se o ticker for ambíguo na data, o comando pede `--isin`. O Didi não escolhe por você.

Saída ilustrativa:

```text
movement #1 recorded: 2024-03-05 compra PETR4 BRPETRACNPR6 qty 100 price 36.50 fees 4.90 value  (revision 413)
```

## Importar um arquivo

### CSV do Didi

```sh
didi portfolio import movimentos.csv --reason "planilha pessoal até 2024"
```

| Coluna | Conteúdo |
| --- | --- |
| `date` | Data do negócio (obrigatória): `2024-03-05`, `20240305` ou `05/03/2024` |
| `type` | Tipo da movimentação (obrigatória) |
| `isin` ou `codneg` | ISIN ou ticker, para os tipos que têm papel |
| `quantity` | Quantidade inteira |
| `price` | Preço unitário |
| `fees` | Custos |
| `value` | Valor em dinheiro ou custo, para os tipos que usam `--value`; em compra, venda e subscrição é ignorado (vale quantidade × preço) |
| `account`, `note` | Texto livre |
| `event_id` | Id do evento (`venda_fracao`) |

O separador pode ser vírgula ou ponto e vírgula (detectado pela primeira linha). Valores aceitam `36.50`, `36,50`, `1.234,56` e `R$ 36,50`. Os nomes das colunas não diferenciam maiúsculas; uma coluna desconhecida recusa o arquivo.

```text
date;type;codneg;quantity;price;fees;value
05/03/2024;compra;PETR4;100;36,50;4,90;
12/09/2024;venda;PETR4;50;40,10;;
01/03/2024;aporte;;;;;5000
```

Regras da importação, iguais para todos os formatos:

- O arquivo inteiro é validado e reprocessado em uma única transação: uma linha ruim, ou uma venda acima da posição, recusa tudo.
- O mesmo arquivo importado de novo é um `noop`.
- Uma linha igual a uma movimentação já registrada por outra via (mesma carteira, data, tipo, ISIN, quantidade, preço e valor) conta como duplicada e é pulada. Por isso você pode importar arquivos de períodos sobrepostos em sequência.
- Duas linhas iguais dentro do **mesmo** arquivo são ambas registradas (duas execuções da mesma ordem).
- O arquivo original é guardado em `~/.didi/originals/portfolio`.

### Extratos da Área do Investidor da B3

```sh
didi portfolio import negociacao-2025.xlsx --format b3
didi portfolio import movimentacao-2025.xlsx --format b3
```

`--format b3` aceita os dois extratos que você exporta da Área do Investidor, em `.xlsx` ou `.csv`. O Didi distingue um do outro pelo cabeçalho.

> **Aviso.** Os leiautes dos dois extratos foram implementados a partir da documentação e de exportações conhecidas, e **ainda não foram validados contra arquivos reais**. Se o seu arquivo tiver uma coluna que o Didi não conhece, a importação é recusada com a lista das colunas desconhecidas, em vez de adivinhar. Confira o resultado com `didi portfolio movements` e `didi portfolio positions` depois da primeira importação.

**Extrato de Negociação** (colunas `Data do Negócio`, `Tipo de Movimentação`, `Mercado`, `Prazo/Vencimento`, `Instituição`, `Código de Negociação`, `Quantidade`, `Preço`, `Valor`):

| Linha | Vira |
| --- | --- |
| `Compra` ou `Venda` no mercado à vista ou fracionário | `compra` ou `venda` na data do negócio; `Instituição` vira a conta |
| Outros mercados (opções, termo...) | Pulada e listada |
| Tipo diferente de compra e venda | Recusa o arquivo |

Esse extrato **não traz custos**. As movimentações entram sem `fees`, o preço médio fica sem eles e a saída avisa. O Didi nunca estima custos.

**Extrato de Movimentação** (colunas `Entrada/Saída`, `Data`, `Movimentação`, `Produto`, `Instituição`, `Quantidade`, `Preço unitário`, `Valor da Operação`). Ele lista tudo o que passou pela custódia, e quase tudo a base já aplica por outra via. Importar linha a linha dobraria posição e caixa, então cada tipo de linha segue uma regra de conciliação:

| Linha (coluna `Movimentação`) | O que o Didi faz |
| --- | --- |
| `Dividendo`, `Juros Sobre Capital Próprio`, `Rendimento` (também com `- Transferido`), crédito | Vira `provento_recebido` na data do crédito, pelo valor da operação. Substitui a estimativa do evento correspondente |
| Os mesmos tipos, débito (estorno) | Pulada e listada |
| `Transferência - Liquidação` | Pulada e contada: é a liquidação de um negócio que o extrato de Negociação traz com a data certa. Com `--with-trades`, crédito vira `compra` e débito vira `venda` **na data de liquidação**, com nota dizendo isso; um negócio igual já registrado nos cinco dias anteriores conta como duplicado |
| `Transferência`, débito e crédito do mesmo papel, data e quantidade | Troca de corretora: a posição não muda, as duas linhas são puladas |
| `Transferência`, débito sem par | Vira `transferencia_saida` |
| `Transferência`, crédito sem par | Pulada, com o comando a rodar: o extrato não traz o custo de aquisição (`add transferencia_entrada ... --value CUSTO`) |
| `Desdobro`, `Grupamento`, `Bonificação em Ativos` | Nunca vira movimentação: a base aplica o evento confirmado. A linha é **conferida** contra os eventos do papel: se há evento confirmado, aparece em `reconciled`; se só há proposta ou não há evento, sai um aviso |
| `Fração em Ativos` | Pulada (a fração já fica pendente no evento) |
| `Leilão de Fração`, crédito | Vira `venda_fracao` da fração pendente mais antiga do papel |
| `Atualização`, `Incorporação`, `Cisão` | Pulada, com aviso para você conferir a posição |
| Direitos e recibos de subscrição | Pulada; registre `subscricao` quando as ações forem creditadas |
| Produto que não é um ticker da B3 (Tesouro, CDB, LCI, fundos) | Pulada como produto fora da base |
| Qualquer outra | Pulada e listada como fora do modelo |

Nada é estimado e nada é lançado duas vezes. Uma linha desconhecida não recusa o arquivo (este extrato é um catálogo aberto); uma coluna desconhecida recusa.

Saída ilustrativa:

```text
completed movimentacao-2025.xlsx (b3 movimentacao) → principal: 42 line(s) · 9 movement(s) created · 0 duplicate(s) · 31 skipped · 2 reconciled · base revision 420
skipped: line 7: Transferência - Liquidação Credito PETR4 - PETROBRAS PN on 2025-01-08: settlement of a trade: import the Negociação extract (trade dates), or pass --with-trades to record it on the settlement date
reconciled: line 19: Dividendo · 100 × 0,25 PETR4 25.00 on 2025-03-20 replaces the estimate of event #901 (dividendo, 100 × 0.25000000000 = 25.00)
warning: 20 'Transferência - Liquidação' line(s) skipped: trades come from the Negociação extract with their trade dates (or pass --with-trades to record them on the settlement date)
```

Leia sempre as linhas `skipped`, `reconciled` e `warning`: elas dizem o que ficou de fora e o que você ainda precisa lançar à mão. A regra completa está no [PRD da carteira, §7.4](../design/PRD-F11-CARTEIRA.md).

## Consultar

Todos os comandos abaixo aceitam `--portfolio NOME` e `--json`. Em JSON, a resposta traz `warnings` (o que vale para este resultado) e `notes` (as convenções que valem sempre).

### Movimentações registradas

```sh
didi portfolio movements --from 2024-01-01
didi portfolio movements --all          # inclui as canceladas
```

É a lista crua do que você registrou, com id, origem e status.

### Posições

```sh
didi portfolio positions
didi portfolio positions --at 2024-12-30
```

Saída ilustrativa:

```text
portfolio principal · at 2024-12-30 · revision 420
TICKER  QTY  AVG      COST     LAST   DATE        VALUE    UNREAL  REALIZED  INCOME  FRACTIONS
PETR4   50   36.5490  1827.45  38.00  2024-12-30  1900.00  72.55   177.55    65.00
cash 2070.00 · market value 1900.00 · total 3970.00 · cost 1827.45 · unrealized 72.55 · realized 177.55 · income 65.00 (estimated 65.00, recorded 0.00)
deposits 3654.90 (implicit 3654.90) · withdrawals 0.00 · 0 event(s) applied
```

- `AVG` é o **preço médio da carteira**: custo total ÷ quantidade, incluindo os custos informados. Ele só coincide com o preço médio fiscal se a carteira contiver todas as posições do mesmo CPF em todas as corretoras.
- `LAST` e `DATE` são o último fechamento até a data de referência. Sem `--at`, a referência é a última observação da base.
- `FRACTIONS` mostra frações pendentes e o id do evento que as gerou.
- Posições encerradas aparecem em linhas `closed`, com o resultado realizado.

### Extrato

```sh
didi portfolio statement --from 2024-01-01
```

Mostra, em ordem de data, as movimentações, os eventos aplicados, os proventos creditados e os fluxos, com o saldo de caixa corrente. Linhas marcadas `[implicit]` são aportes implícitos; `[estimated]` são proventos estimados.

### Proventos

```sh
didi portfolio income --from 2024-01-01
didi portfolio income --from 2024-01-01 --by type      # ou month, isin
```

Cada linha traz bruto, IRRF e líquido, e um status:

| Status | Significado |
| --- | --- |
| `estimated` | Calculado: evento em dinheiro confirmado × sua posição na data-com (último dia com direito ao provento), creditado na data de pagamento |
| `estimated (ex date)` | O evento não tem data de pagamento; o crédito foi lançado na data ex |
| `recorded` | Um `provento_recebido` que você registrou; vale pelo valor informado |
| `superseded` | Estimativa substituída por um `provento_recebido`; aparece para transparência e fica fora dos totais |

Regras da estimativa:

- `dividendo` e `rendimento` entram **brutos**.
- `jcp` (juros sobre capital próprio) entra **líquido do imposto retido na fonte**, pela alíquota vigente na data de pagamento: 15 % até 31/12/2025 e 17,5 % a partir de 01/01/2026. É uma retenção mecânica, não uma apuração.
- `provento_dinheiro` (a fonte não disse se é dividendo ou JCP) entra bruto, com aviso: se era JCP, o valor recebido foi menor.
- Um `provento_recebido` substitui, entre as estimativas do mesmo papel creditadas a até 7 dias, a de valor mais próximo, uma para uma.

Para FIIs, BDRs e ETFs só há estimativa se você tiver importado os eventos (`didi events import-csv`).

### Rentabilidade

```sh
didi portfolio performance
didi portfolio performance --from 2024-01-01 --benchmark CDI --real
didi portfolio performance --cash-mode none --rolling
```

Duas medidas respondem a perguntas diferentes:

| Medida | Pergunta | Como |
| --- | --- | --- |
| **TWR** (retorno ponderado pelo tempo) | "Como os ativos foram, independente de quando eu coloquei dinheiro?" | Encadeia os retornos diários; os aportes e retiradas do dia entram no início do dia e não contam como ganho nem perda |
| **MWR** (retorno ponderado pelo dinheiro, XIRR) | "Como o **meu dinheiro** foi?" | Taxa anual que iguala os aportes, as retiradas e o valor final; pesa mais os períodos em que havia mais dinheiro investido |

Exemplo: se você aportou muito pouco antes de uma queda, o TWR pode ser positivo e o MWR negativo. Os dois estão certos; medem coisas diferentes. Quando o MWR não tem solução, a saída mostra `n/a` e o motivo.

CAGR (taxa anual composta), volatilidade e drawdown (queda desde o pico) saem da série diária de TWR, com as mesmas convenções de `didi indicators` ([Indicadores](analytics.md)).

| Flag | Efeito |
| --- | --- |
| `--from`, `--to` | Janela. Padrão: da primeira movimentação à última observação da base. Um `--from` anterior à primeira movimentação é recortado, com aviso |
| `--benchmark` | Compara com `CDI`, `SELIC` ou um ticker da base (`BOVA11` como aproximação do Ibovespa). A comparação cobre as datas comuns às duas séries e diz quais |
| `--real` | Deflaciona o TWR pelo IPCA em meses inteiros. Se o IPCA do último mês ainda não foi publicado, a janela é recortada e a saída diz `CLIPPED` |
| `--cash-mode implicit` (padrão) | A carteira é posições + caixa a 0 %. Fluxos externos são os aportes e retiradas, explícitos e implícitos |
| `--cash-mode none` | Só os ativos: cada compra é uma entrada, cada venda e cada provento é uma saída. O caixa fica de fora |
| `--rolling` | Imprime as linhas diárias (valor de mercado, caixa, valor, fluxo, retorno, índice, drawdown) |

`--benchmark` e `--real` precisam das séries do Banco Central: rode `didi rates update` antes.

Saída ilustrativa:

```text
portfolio principal · 2024-03-05 → 2024-12-30 (base 2024-03-04) · 207 trading days · cash mode implicit · revision 420
value         0.00 → 3970.00
flows         deposits 3654.90 (implicit 3654.90) · withdrawals 0.00 · net 3654.90
result        315.10 = realized 177.55 + income 65.00 + unrealized 72.55
TWR           +8.62%   CAGR +10.60% a.a.
MWR (XIRR)    +10.55% a.a.
volatility    21.50% a.a. · max drawdown -9.80% (2024-05-20 → 2024-06-14) · best/worst day +3.10% / -4.20%
vs CDI        +8.62% (portfolio) vs +8.90% · excess -0.28 pp · relative -0.26% · 206 common dates 2024-03-04 → 2024-12-27
TWR: flows at the start of the day; MWR: annual XIRR; cash at 0%; estimated income and implicit deposits declared; not a recommendation (ADR-0001), not a tax computation (ADR-0002)
```

No modo padrão, o caixa parado rende 0 %. Uma carteira com muito caixa tende a ficar abaixo do CDI só por isso; `--cash-mode none` mostra os ativos sozinhos.

### Vendas por mês e classe

```sh
didi portfolio sales --year 2025
didi portfolio sales --from 2025-01-01 --to 2025-06-30
```

Lista cada venda (e cada leilão de fração) com bruto, custos, líquido, custo médio baixado e resultado, e depois soma **por mês e por classe de ativo**. Na tabela, `*` marca uma classe fixada por você e `?` marca custos não informados.

**Isto é um insumo, não uma apuração de imposto.** A soma é por mês e por classe porque as regras fiscais diferem por classe e olham o total vendido no mês. Mas o Didi não conhece as suas vendas em outras corretoras ou carteiras, as isenções, a compensação de prejuízos nem as regras de day-trade, e o preço médio é o da carteira, não necessariamente o fiscal. Use os números como ponto de partida para o seu próprio trabalho ou o do seu contador.

## Classes de ativo

```sh
didi portfolio classes                  # a classe de cada papel do livro
didi portfolio class XXXX11             # consulta um papel
didi portfolio class XXXX11 fii --note "regulamento do fundo"
didi portfolio class XXXX11 --unset     # desfaz a correção
```

As classes são `acao`, `unit`, `bdr`, `fii`, `fiagro`, `etf`, `cota`, `direito`, `recibo`, `bonus` e `desconhecida`.

A classe vem de uma regra fixa sobre dois campos dos arquivos da B3: a especificação do papel (`especi`: ON, PN, UNT, CI...) e o histórico de códigos BDI (o código que a B3 usa para agrupar os papéis) pelos quais o ISIN passou. Dois limites:

- **`cota` significa indeterminado.** Desde 28/10/2025 a B3 lista FIIs, Fiagros e ETFs lado a lado no BDI 14, e a base não consegue distinguir uma cota que surgiu depois disso. Fixe a classe com `didi portfolio class TICKER fii|fiagro|etf`.
- **`etf` não separa ETF de renda fixa de ETF de ações**, que têm tratamento fiscal diferente.

A correção manual (`override`) é um fato declarado por você e fica gravada, com a nota. A saída mostra o que a regra diria.

## Várias carteiras

```sh
didi portfolio create filhos --desc "carteira das crianças"
didi portfolio list
didi portfolio add compra BOVA11 10 @ 120.00 --date 2025-02-03 --portfolio filhos
didi portfolio positions --portfolio filhos
```

A carteira `principal` é criada no primeiro uso e é a usada quando você não passa `--portfolio`. As outras precisam ser criadas antes com `create` (nome de 1 a 40 caracteres: letras, dígitos, `.`, `_` ou `-`). Cada carteira tem seu próprio livro, seu preço médio e seu caixa.

## Cancelar uma movimentação

```sh
didi portfolio cancel 17 --reason "lançado em dobro"
```

Nada é apagado. A movimentação fica com status `cancelado`, com o motivo, e continua visível em `didi portfolio movements --all`. O livro é reprocessado sem ela; se o cancelamento deixar uma venda posterior sem posição, ele é recusado. Para corrigir um valor, cancele e registre de novo.

## Premissas declaradas que você precisa ler

Os resultados da carteira dependem de suposições. Cada uma aparece na saída; não as ignore ao repassar um número.

| Premissa | Onde aparece | O que significa |
| --- | --- | --- |
| **Aporte implícito** | `implicit` nos totais de `positions` e `performance`; `[implicit]` no extrato; `implicit: true` nos fluxos do JSON | Uma compra sem saldo de caixa gera, na mesma data, um aporte do valor que faltou. Se você só registra compras e vendas, todos os aportes serão implícitos. Registre `aporte` e `retirada` para ter o retrato fiel da conta |
| **Caixa a 0 %** | Linha final de `performance` | O saldo de caixa não rende nada |
| **Provento estimado** | `estimated` em `income`; `[estimated]` no extrato; `estimated: true` no JSON | Calculado de evento × posição, não é o que caiu na conta. Depende de a base ter o evento confirmado. Registre `provento_recebido` para substituir |
| **Custos ausentes** | Aviso por papel em `positions`; `?` em `sales`; `fees_informed: false` no JSON | Alguma compra ou venda veio sem custos (o extrato da B3 não os traz). O preço médio fica sem eles; o Didi nunca estima custos |
| **Cotação defasada** | `stale_days` por posição no JSON; aviso quando passa de 10 dias úteis | O papel não tem cotação na data de referência e foi avaliado pelo último fechamento disponível. Um papel sem nenhuma cotação até a data não é avaliado |
| **Fração pendente** | Coluna `FRACTIONS` em `positions` | Um desdobramento, grupamento ou bonificação deixou uma parte não inteira, que fica pendente até você registrar `venda_fracao` com o valor do leilão |
| **Bonificação sem valor declarado** | Aviso | O custo da posição não aumenta (preço médio menor, ganho realizado maior). Corrija com `transferencia_entrada` pelo custo atribuído |
| **Evento não aplicado** | Aviso | Um evento confirmado sem data ex ou sem fator, ou um provento sem data de pagamento nem data ex, não entra |

Lembre também que só eventos **confirmados** entram: uma proposta do detector ainda não confirmada não altera a posição.

## Privacidade

Sua carteira é dado pessoal e fica só na sua máquina, no mesmo banco de dados local (`~/.didi`). O Didi não envia nada para fora.

Dois pontos de atenção:

- **Assistentes (MCP).** As ferramentas da carteira ficam ligadas por padrão no servidor MCP, e o que o assistente ler passa pelo serviço de IA que você usa. Para escondê-las: `didi mcp --no-portfolio`. Veja [MCP](mcp.md).
- **API HTTP.** `didi serve` expõe as rotas da carteira em `127.0.0.1`, sem autenticação. Para escondê-las: `didi serve --no-portfolio`. Se você usar `--allow-remote`, a carteira vai junto, a menos que passe `--no-portfolio`. Veja [API HTTP](http-api.md).

O `didi backup` inclui a carteira: guarde a cópia com o mesmo cuidado ([Backup](backup.md)).

## Exportar

Todos os comandos aceitam `--json`. `positions`, `statement`, `income`, `sales`, `classes` e `performance --rolling` aceitam `--csv`; `--locale br` troca para ponto e vírgula e vírgula decimal. As flags globais vêm antes do comando:

```sh
didi --csv --locale br portfolio income --from 2025-01-01 > proventos-2025.csv
```

## Veja também

- [Eventos corporativos e série ajustada](events.md)
- [Indicadores, benchmarks e retorno real](analytics.md)
- [Fontes de dados, limites e aviso legal](data-sources.md)
- [ADR-0002 — custo médio, caixa implícito, imposto fora](../design/adr/0002-carteira-custo-caixa-imposto.md)
- [PRD da Fase 11 — carteira](../design/PRD-F11-CARTEIRA.md)
