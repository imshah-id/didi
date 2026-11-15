# Didi — Fase 12: triagem por sinais (consulta transversal)

**Status:** implementada (F12.0 e F12.1 em 14/11/2026, F12.2 em 15/11/2026); roteiro MCP rodado em 15/11/2026 (ver roadmap) · **Data:** 14/11/2026  
**Base:** [ADR-0001](adr/0001-recomendacoes.md) (regras 1 e 2),
[PRD-F8](PRD-F8-SINAIS.md) (sinais), [PRD-F6](PRD-F6-EVENTOS.md) (eventos),
[FII-RENDIMENTOS.md](FII-RENDIMENTOS.md) (F6.1/F6.2).

## 1. Problema

Em 14/11/2026 um assistente com o MCP do Didi recebeu "monte uma carteira de
dividendos". Respondeu dentro da moldura da ADR-0001, mas declarou que não
conseguia partir da base: *"não existe uma consulta de todos os tickers
ordenados por yield; eu precisaria consultar ticker a ticker"*.

É verdade. Os 20 sinais da F8 respondem "como está **este** papel?". Nenhuma
porta responde "**quais** papéis estão nesta condição?". Com 4.173
instrumentos, a pergunta transversal exige milhares de chamadas a
`get_signals`, ou — o que acontece na prática — o assistente escolhe de
memória meia dúzia de tickers conhecidos e consulta só esses. O universo
passa a ser decidido pelo que o modelo lembra, não pelo que está na base.
Isso é pior para a disciplina da ADR-0001 do que a consulta que falta.

A mesma resposta revelou um segundo defeito, menor: o assistente afirmou que
FIIs estão "fora do escopo de proventos". A frase vem de `known_gaps` em
`get_coverage`, que não menciona a importação manual por CSV da F6.2.

## 2. Solução

Uma consulta que aplica **critérios informados por quem chama** sobre os
sinais já existentes e devolve os instrumentos que os satisfazem, com os
valores, as datas e o que ficou de fora. Camada `screen` sobre `signals`;
portas de sempre: `didi screen`, `screen_signals`, `GET /v1/screen`,
`Client.Screen`.

Exemplo:

```
didi screen --where 'trailing_yield_12m>=0.06' \
            --where 'median_volume_21d>=5000000' \
            --order trailing_yield_12m:desc --limit 25
```

### Por que isto não é ranking nem recomendação

A ADR-0001 proíbe vocabulário de ação (regra 1) e agregação em veredito
(regra 2). A triagem fica dentro das duas se, e só se:

- cada critério compara **um** sinal com um limiar dado pelo chamador;
- a ordenação usa **um** sinal, declarado na resposta, ou nenhum;
- o Didi não traz limiares, listas ou combinações prontas.

Filtrar e ordenar por um fato datado continua sendo consulta a fatos. O que
transformaria isso em juízo — peso entre sinais, nota, "os melhores" — está
vedado no §4. O entendimento está registrado na Emenda 1 da ADR-0001 (regra
2-A), aceita em 14/11/2026.

### Defaults

| Tema | Default | Por quê |
| --- | --- | --- |
| Critérios | Lista de `{signal, op, value}` unida por **E**. Operadores: `>=`, `<=`, `>`, `<`, `=`. Sem OU, sem expressões entre sinais | Um fato por comparação; expressão composta é o primeiro passo de um score |
| Sinais aceitos | Só os escalares da F8 (retornos, distâncias, volatilidade, drawdown, `at_52w_*`, `trailing_distributions_12m`, `trailing_yield_12m`, `last_close`, `days_since_last_observation`) mais os dois novos abaixo. `last_distribution` e `upcoming_payments` são estruturas e não entram | Critério precisa de número |
| Ordenação | Sem `--order`: **alfabética por ticker**. Com `--order`: um sinal, direção explícita; a resposta repete `ordered_by` | A ordem padrão não pode parecer mérito |
| Universo | Mercado à vista, lote-padrão (`codbdi` 02), com última observação a no máximo 5 dias úteis do **último pregão da base** (não de hoje: uma base desatualizada continua consultável, e `days_since_last_observation` diz o atraso). Alternativas explícitas: `--bdi`, `--tickers` (dispensa o BDI padrão), `--max-stale-days` | Exclui opções, termo, fracionário, direitos e papéis mortos sem o chamador precisar saber disso |
| `as_of` | Por linha, a última observação do instrumento; `today` informado como na F8 | Papéis param em datas diferentes |
| Ausência | Instrumento em que um sinal do critério está indisponível **não é avaliado**: não entra no resultado e é contado em `not_evaluated` por motivo | Ausência ≠ zero. Papel sem evento na base não tem "yield 0 %" |
| Colunas | Sinais citados em critérios e ordenação + contexto fixo: `last_close`, `as_of`, `median_volume_21d`, `distributions_count_12m` | O contexto fixo impede ler o yield isolado (ver §3) |
| Tamanho | `limit` padrão 25, máximo 100, cursor; `matched` traz o total | A F3 mostrou que 500 itens é demais para o modelo |
| Classes | Sem deduplicação: PETR3 e PETR4 são duas linhas, cada uma com seu ISIN | Tickers não são identidades (PRD §6) |
| Cálculo | Sob demanda, sem tabela nova (schema continua v5), com até 8 leituras em paralelo; os sinais calculados ficam em memória por revisão da base + `today` e servem a qualquer critério seguinte | Sinal é derivação declarada, não fato armazenado |

### Sinais novos (entram também em `get_signals`)

| Nome | Valor | Fonte |
| --- | --- | --- |
| `median_volume_21d` | mediana do volume financeiro diário nas últimas 21 observações | bruta |
| `distributions_count_12m` | número de proventos confirmados com data-com nos últimos 365 dias (hoje vai só no detalhe de `trailing_distributions_12m`) | eventos |

Ambos passam por `CheckName`.

### Forma da resposta

```
{ revision, today, summary,
  universe: {tpmerc, codbdi, tickers, max_stale_days, reference_date,
             size, excluded_stale, unknown_tickers},
  criteria: [{signal, op, value}], ordered_by: {signal, direction} | null,
  columns: [...], matched,
  not_evaluated: [{reason, count, example}],
  rows: [{codneg, codbdi, isin, name, especi, as_of,
          signals: {nome: {value, unit, window}}}],
  next_cursor, notes: [...] }
```

`summary` é uma frase pronta com universo, aprovados e não avaliados (com
os motivos), feita para o assistente repetir ao usuário; entrou em
15/11/2026, depois que um roteiro mostrou o assistente omitindo esses
números.

`notes` repete as lacunas que afetam os critérios usados — por exemplo, com
critério de yield: "proventos de FIIs, BDRs e ETFs só existem se importados
por CSV; instrumentos sem evento na base ficaram em `not_evaluated`".

## 3. Riscos de leitura

- **Yield alto por queda de preço ou provento extraordinário.**
  `trailing_yield_12m` no topo de uma lista favorece exatamente esses casos.
  Mitigação: `distributions_count_12m` e `last_close` sempre presentes, e a
  descrição da tool diz que yield passado é fato do período, não previsão.
- **A lista vira "a carteira".** Mitigação na descrição de `screen_signals`:
  o resultado é o conjunto que satisfaz critérios **do chamador**; escolher,
  pesar e concluir é do assistente, que deve dizer isso e que não substitui
  profissional habilitado (texto da ADR-0001 regra 3).
- **Universo padrão esconde coisas.** Mitigação: `universe` e
  `not_evaluated` sempre na resposta, nunca omitidos quando vazios.

## 4. Fora do escopo

- Score, nota, pontuação ou ordenação por mais de um sinal.
- Critérios, limiares ou listas pré-definidas ("maiores pagadores").
- Pesos, alocação, número de cotas, rebalanceamento — montar a carteira.
- Fundamentos (payout, lucro, dívida): a base não tem; gatilho de revisão já
  previsto na ADR-0001.
- Setor ou segmento: o COTAHIST não traz. Diversificação setorial não pode
  ser verificada pelo Didi; a tool deve dizer isso em `notes`.
- Triagens salvas e alertas (UC-14).

## 5. Emenda associada (independente da triagem)

`known_gaps` em `get_coverage` (`internal/events/read.go`) e as instruções do
servidor MCP passam a dizer que proventos de FIIs, BDRs e ETFs **não têm
fonte automática** e podem ser importados com `didi events import-csv`
(F6.2), em vez de "fora do escopo". Pode sair antes da F12.

## 6. Fatias

| Fatia | Conteúdo |
| --- | --- |
| F12.0 | Emenda do §5 e [Emenda 1 da ADR-0001](adr/0001-recomendacoes.md#emenda-1--triagem-por-sinais-14112026) — **feita em 14/11/2026**; a emenda foi aceita no mesmo dia |
| F12.1 | Sinais novos; termos proibidos da regra 2-A em `CheckName` (`top`, `best`, `worst`, `rank`, `pick`, `winner`); pacote `screen` (universo, critérios, `not_evaluated`, ordenação, cursor); `didi screen` com `--csv` — **feita em 14/11/2026** |
| F12.2 | `screen_signals`, `GET /v1/screen` (com `format=csv`), `Client.Screen` — **feita em 15/11/2026**; roteiro MCP rodado em 15/11/2026 |

## 7. Aceite

| Cenário | Verificável |
| --- | --- |
| Base sintética: três papéis com yield 4 %, 7 %, 9 % e um sem eventos; critério `trailing_yield_12m>=0.06` | Dois em `rows`; o sem eventos em `not_evaluated` com motivo; o de 4 % fora dos dois |
| Sem `--order` | Ordem alfabética; `ordered_by` nulo |
| Dois sinais em `--order`, operador OU, ou sinal estrutural em critério | Erro de validação com a regra citada |
| Papel sem observação há 30 pregões | Fora do universo padrão; entra com `--max-stale-days 40` |
| Opção, fracionário e direito de subscrição na base | Fora do universo padrão |
| Série curta (10 obs) com critério em `return_252d` | Em `not_evaluated`, motivo de janela incompleta |
| Mesma consulta, mesma revisão | Resultado idêntico; segunda chamada vem da memória |
| Vocabulário | `CheckName` cobre os sinais novos; nomes de tool, flags e campos sem termo proibido |
| Base real | Tempo da consulta padrão sobre o universo inteiro medido e registrado no roadmap |
| MCP, "monte uma carteira de dividendos" | O assistente pergunta ou declara critérios, chama `screen_signals`, mostra universo e não avaliados, e fecha dizendo que a seleção é dele |

## 8. Perguntas em aberto

1. **Desempenho — respondida em 14/11/2026.** Base real (revisão 3018):
   universo padrão de 346 instrumentos, consulta fria em ~7 s sequencial e
   ~2,5 s com 8 leituras em paralelo; não foi preciso materializar nem mudar
   o schema. No servidor (F12.2) só a primeira consulta de cada revisão e dia
   paga esse custo.
2. **Nome.** `screen` descreve a ação de quem consulta, não a de comprar ou
   vender, e me parece dentro da regra 1. Alternativa neutra: `didi scan` /
   `find_by_signals`.
3. **Concentração do yield.** Um sinal com a fração do maior provento no
   total de 12 meses distinguiria extraordinário de recorrente. É fato, mas
   é também um passo na direção de "qualidade do dividendo". Deixei fora.
4. **Universo padrão para FIIs.** `codbdi` 12 fica acessível por `--bdi`,
   mas só faz sentido com rendimentos importados. Avisar em `notes` basta?
