# Conceitos e semântica

**Idioma:** Português · [English](../en/concepts.md)

Esta página reúne as ideias que você precisa ter em mente para ler
corretamente o que o Didi devolve: o que identifica um instrumento, o que é um
preço nominal e um preço ajustado, o que significa uma data sem linha, o que é
a revisão da base e onde termina o fato e começa o juízo. Vale para a CLI, o
servidor MCP, a API HTTP e o pacote Go, que compartilham o mesmo núcleo e os
mesmos avisos.

## Identidade de um instrumento

No Didi, um instrumento é a combinação de três campos do arquivo COTAHIST:

| Campo | Nome na base | O que é |
| --- | --- | --- |
| Ticker | `codneg` | O código de negociação, como `PETR4`. |
| Mercado | `tpmerc` | O tipo de mercado. O Didi guarda só `010`, o mercado à vista. |
| BDI | `codbdi` | O código do Boletim Diário de Informações, que classifica o papel e o tipo de lote. `02` é o lote-padrão. |

Um mesmo ticker pode aparecer com mais de um BDI ao longo do tempo: cada
combinação é uma série separada. Na saída de texto os três aparecem juntos,
como `PETR4/010/02`. Para ver as séries de um ticker, use `didi search PETR4`;
para a distribuição por BDI, `didi search --group-by codbdi`.

Duas consequências práticas:

- **Tickers não são identidades permanentes.** A mesma companhia pode aparecer
  sob códigos diferentes ao longo dos anos. O Didi não reconcilia: cada ticker
  é lido como está no arquivo.
- **O ISIN é a chave dos eventos.** O ISIN (International Securities
  Identification Number, como `BRPETRACNPR6`) é o código internacional do
  papel. Cada observação guarda o ISIN daquele dia, e os eventos corporativos
  são registrados por ISIN; é por ele que um provento chega à série de um
  ticker.

Comandos que calculam sobre uma única série (`indicators`, `signals`,
`compare`, `real`) exigem `--bdi` quando o ticker tem mais de uma.

## Preços nominais

`didi query`, `didi latest` e as tools e rotas equivalentes devolvem os preços
**como foram negociados no dia**. Eles não são ajustados por dividendos,
desdobramentos, grupamentos nem inflação.

Uma série nominal não é uma série de retorno. Uma queda de 50% de um dia para
o outro pode ser um desdobramento de 1 para 2; uma série que parece parada
pode ter pago proventos o tempo todo. Para comparar preços ao longo do tempo,
use a série ajustada.

## Preços ajustados

`didi adjusted` (ou `didi query --adjusted`) devolve, ao lado do preço
negociado, o preço **ajustado para trás** pelos eventos corporativos
confirmados: os preços anteriores a cada data ex são multiplicados por um
fator, de modo que a série fique contínua.

| Evento | Fator aplicado aos preços anteriores à data ex |
| --- | --- |
| Provento em dinheiro | `(Pcom − D × fatcot) / Pcom`, em que `Pcom` é o fechamento do próprio instrumento na data-com e `D` o valor bruto por unidade. |
| Desdobramento, bonificação, grupamento | Quantidade antiga dividida pela nova. |

As quantidades negociadas são escaladas pelo inverso dos fatores de eventos em
ações; o volume financeiro não muda.

Há dois modos:

| Modo | O que aplica | Quando usar |
| --- | --- | --- |
| `all` (padrão) | Eventos em ações e proventos em dinheiro. | Aproximar o retorno de preço mais proventos. |
| `stock` | Só os eventos que mudam a quantidade de ações. | Tirar os degraus de desdobramentos e grupamentos, mantendo o preço sem o efeito dos proventos. |

O que guardar sobre a série ajustada:

- **É derivada.** É recalculada a cada consulta e nunca é gravada; a série
  bruta nunca muda. Se um evento for confirmado, corrigido ou cancelado, a
  série ajustada muda junto. A resposta informa a revisão e os eventos usados.
- **Usa valores brutos.** Os proventos entram pelo valor bruto, sem imposto e
  sem reinvestimento. Com o modo `all`, o retorno aproxima preço mais
  proventos antes de impostos; **não é retorno total líquido**.
- **Só vale onde há eventos.** A cobertura automática de proventos em dinheiro
  começa em outubro de 2022; trechos anteriores só são ajustados pelos eventos
  que você lançou ou confirmou.
- **Pode ter trechos não ajustáveis.** Quando falta o preço na data-com, a
  moeda difere ou o evento está incompleto, as linhas do trecho vêm com
  `adjustable=false` e sem preços ajustados (na saída de texto, `(n/a)`). Com
  `--strict`, o comando falha em vez de devolver uma série parcial.

Detalhes do cálculo em [Eventos corporativos](events.md).

## Fator de cotação e moeda por linha

Cada linha traz a sua própria moeda (`currency`, o campo MODREF do arquivo) e
o seu próprio fator de cotação (`fatcot`). O fator de cotação diz a quantas
unidades o preço se refere: `1` significa preço por unidade; `1000`, preço por
lote de mil.

Linhas com `fatcot` ou moeda diferentes **não são diretamente comparáveis**.
Antes de calcular uma variação entre duas datas, confira se os dois campos são
iguais nas duas linhas.

## Ausência de linha não é zero

Uma data sem linha significa que **não há observação na base** para aquele
instrumento naquele dia. Não é preço zero, não é volume zero e não é
preenchida com o valor anterior.

A ausência pode ter várias causas, que a base não distingue sozinha: o papel
não negociou, o pregão não existiu, o arquivo daquele dia não foi importado.
Use `didi coverage` para ver o que foi carregado; a contagem de linhas por
período mostra o que há, mas não prova que todos os pregões esperados estão
presentes.

O mesmo princípio vale em toda parte: o Didi declara o que não sabe em vez de
supor. Veja [Ausente, indisponível, não avaliado](#ausente-indisponível-não-avaliado).

## Volume financeiro e quantidade

São duas medidas diferentes:

- **Quantidade** (`quantity`): o número de unidades negociadas.
- **Volume** (`volume`): o volume financeiro, em moeda.

`trades` é o número de negócios.

## "Última cotação" é a última importada

`didi latest` devolve a última observação **que a base tem**, não a última
negociação que ocorreu no mercado. Se a base está três dias atrasada, a
"última" cotação tem três dias. Confira sempre a data que acompanha o valor e,
em dúvida, a linha `freshness` de `didi status`.

## Revisão da base e cursores

A **revisão** é um contador que sobe sempre que a base muda: uma carga que
acrescenta cotações, um conflito resolvido, um evento confirmado ou cancelado,
uma atualização de taxas, uma movimentação de carteira. Toda resposta informa a revisão em que foi calculada (na API HTTP,
também no cabeçalho `X-Didi-Revision`).

Ela serve para duas coisas:

- **Saber se dois resultados são comparáveis.** Valores derivados (série
  ajustada, indicadores, posição da carteira) calculados em revisões
  diferentes podem diferir sem que haja erro.
- **Proteger a paginação.** Consultas longas vêm em páginas, e cada página
  traz um cursor para a seguinte. O cursor é preso à revisão em que foi
  emitido: se a base mudar no meio, a continuação é recusada e você recomeça a
  consulta. Sem isso, as páginas poderiam misturar dois estados da base.

## Garantias de carga

| Garantia | O que significa |
| --- | --- |
| Atômica | Uma carga que falha ou é interrompida não deixa nada visível na base. |
| Idempotente | O mesmo arquivo, reconhecido pelo SHA-256 do conteúdo, é registrado como `noop`. Uma observação que já existe com valores idênticos, vinda de outro arquivo, é contada como duplicada. |
| Conflito explícito | Uma observação que já existe com valores **diferentes** é registrada como conflito, e o dado existente é mantido até você decidir com `didi resolve`. Nada é sobrescrito em silêncio. |
| Proveniência | Cada cotação aponta para a carga e a linha do arquivo de onde veio, e o arquivo original é preservado em `originals/`. |

## Fato, estatística derivada e juízo

O Didi separa três coisas.

| Camada | Exemplos | Natureza |
| --- | --- | --- |
| Fatos | Cotações importadas, eventos confirmados, taxas de referência, as movimentações que você registrou. | Gravados na base, com proveniência. |
| Estatísticas derivadas | Série ajustada, indicadores, sinais, comparação com benchmark, retorno real, posição e rentabilidade da carteira. | Calculadas na hora, nunca gravadas; mudam quando os fatos mudam. |
| Juízo | "Vale comprar?", "está caro?", "quanto devo de imposto?" | **Fora do Didi.** |

Duas decisões de projeto fixam essa fronteira:

- **Sem recomendações** ([ADR-0001](../design/adr/0001-recomendacoes.md)). O
  Didi não recomenda comprar, vender ou manter, e nada do que devolve é sinal
  de compra ou venda. Os sinais são afirmações factuais datadas ("o fechamento
  está a tanto da média de 200 dias"), sem vocabulário de avaliação. A triagem
  (`didi screen`) lista os instrumentos que satisfazem critérios **que você
  escolheu**: não há listas prontas nem limiares embutidos, e a ordem do
  resultado é a de um fato, não de mérito. A conclusão é sua, e não substitui
  um profissional habilitado.
- **Sem apuração de imposto** ([ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md)).
  A carteira expõe insumos (vendas por mês e classe, resultado realizado,
  preço médio), não o valor devido. O preço médio é o da carteira registrada,
  que só coincide com o fiscal se ela contiver todas as posições do mesmo CPF.

## Eventos corporativos

### Tipos

| Tipo | O que é |
| --- | --- |
| `dividendo` | Dividendo em dinheiro. |
| `jcp` | Juros sobre capital próprio (JCP), provento em dinheiro sujeito a imposto retido na fonte. |
| `rendimento` | Rendimento distribuído por fundos (por exemplo, fundos imobiliários). |
| `provento_dinheiro` | Provento em dinheiro cujo tipo (dividendo ou JCP) a fonte não informou de forma inequívoca. |
| `desdobramento` | Cada ação vira várias. |
| `grupamento` | Várias ações viram uma. |
| `bonificacao` | Ações novas distribuídas aos acionistas. |

### Status

| Status | Significado | Entra no ajuste? |
| --- | --- | --- |
| `proposto` | Sugerido pelo detector de saltos de preço; aguarda a sua decisão. | Não |
| `confirmado` | Lido de um documento da fonte, lançado ou confirmado por você. | **Sim** |
| `rejeitado` | Proposta que você descartou. | Não |
| `cancelado` | Substituído por uma reapresentação da companhia ou por uma correção manual; guarda um ponteiro para o evento que o substituiu. | Não |

**Só eventos confirmados ajustam séries**, entram em indicadores e sinais e
movem a carteira. Eventos da fonte nunca são editados: uma correção cria um
evento novo e cancela o anterior. Toda ação manual exige um motivo
(`--reason`) e fica na trilha de auditoria.

### As três datas

| Data | O que marca |
| --- | --- |
| Data-com (`com_date`) | O último dia em que quem tem o papel tem direito ao evento. |
| Data ex (`ex_date`) | O primeiro pregão em que o papel negocia sem o direito. É a partir dela que o ajuste de preço se aplica. |
| Pagamento (`payment_date`) | Quando o dinheiro é creditado. |

Quando a fonte não informa a data ex, o Didi a deriva do calendário da própria
base: o primeiro pregão depois da data-com. Esses casos vêm marcados
(`ex_date_derived` no JSON; `ex*` na saída de texto).

### Valores brutos

Os valores de proventos são **brutos, por unidade**, na escala fixa de onze
casas decimais do formulário da CVM. O ajuste de preços e o rendimento
(yield) dos sinais usam o valor bruto. A carteira é o único lugar que desconta
imposto retido, e só no caso do JCP; veja [Carteira](portfolio.md).

### Cobertura da fonte

| O quê | Fonte automática |
| --- | --- |
| Proventos em dinheiro de companhias | CVM, desde outubro de 2022. Antes disso, só o que você lançar. |
| Desdobramentos, grupamentos, bonificações | Nenhuma estruturada: vêm do detector de saltos de preço mais a sua confirmação. |
| Proventos de fundos imobiliários, BDRs e ETFs | Nenhuma: existem na base apenas se você os importou (`didi events import-csv`). |

Para esses últimos, não haver eventos significa "não importado", não "não
pagou nada". `didi events coverage` lista as lacunas conhecidas da sua base.

## Ausente, indisponível, não avaliado

Quando o Didi não tem como calcular algo, ele diz isso com um campo próprio e
não com um zero. Os principais casos:

| Onde | O que aparece | Como ler |
| --- | --- | --- |
| Série de preços | Lista `instruments` vazia; no texto, `no instrument "X" in the base`. | O ticker é desconhecido da base. |
| Série de preços | `instruments` preenchida e `items` vazia; no texto, `instrument known, no observations in range`. | O instrumento existe, mas não há observações no intervalo. |
| `latest` | `not_found`; no texto, `X: not in the base`. | Ticker desconhecido da base. |
| Série ajustada | `adjustable=false`, lista `unadjustable` com o motivo. | O trecho não pôde ser ajustado; não há preço ajustado para ele. |
| Indicadores | `clipped=true` com `clip_reason`; no texto, `CLIPPED: ...`. | Um trecho anterior da janela não pôde ser ajustado e ficou de fora: o cálculo cobre só o trecho em `covered`. Uma janela que apenas começa antes da base não conta como cortada; compare `requested` com `covered`. |
| Sinais | Lista `unavailable`, com nome e motivo. | Aquele sinal não pôde ser calculado para o instrumento. |
| Triagem | `not_evaluated`, com contagem, motivo e exemplo. | Instrumentos para os quais um sinal usado no critério não existe. Eles **nem satisfazem nem falham** o critério. |
| Eventos de FIIs, BDRs, ETFs | Nenhum evento. | Não importado. |
| Carteira | `stale_days`, avisos (`warnings`), `estimated=true`, `implicit=true`. | Cotação defasada, valor estimado ou aporte presumido: declarados, não escondidos. |

A regra geral: **ausência nunca é tratada como zero**. Um papel sem proventos
na base não tem "yield zero"; tem yield desconhecido. Ao apresentar um
resultado a outra pessoa, leve junto o que ficou de fora.

## Escopo

- **Mercado**: somente o mercado à vista (`tpmerc = 010`). Registros de outros
  mercados são contados na carga como `out of scope` e
  não são gravados.
- **Papéis**: todos os códigos BDI do mercado à vista, o que inclui ações,
  units, fundos imobiliários, ETFs, BDRs e o mercado fracionário.
- **Frequência**: diária. Não há dados intradiários.
- **O que não existe na base**: classificação setorial e dados fundamentalistas
  (lucro, payout, dívida).

## Veja também

- [Primeiros passos](getting-started.md)
- [Eventos corporativos](events.md)
- [Indicadores, benchmarks e retorno real](analytics.md)
- [Sinais e triagem](signals-and-screening.md)
- [Fontes de dados](data-sources.md)
