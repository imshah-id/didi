# Didi — Fase 8: sinais descritivos

**Status:** defaults recomendados (valem salvo veto) · **Data:** 08/11/2026  
**Base:** [ADR-0001](adr/0001-recomendacoes.md) (decorrência b),
[PRD-F7](PRD-F7-INTEGRACAO.md) (indicadores).

## 1. Problema

Perguntas como "está perto da máxima?", "quanto já caiu do topo?", "qual o
yield dos últimos 12 meses?" são respondidas hoje com `get_indicators` mais
contas na cabeça do assistente. A ADR-0001 decidiu que o Didi não recomenda,
mas pode nomear **condições factuais** da série — desde que o vocabulário
descreva a condição e nunca a ação.

## 2. Solução

Uma camada `signals` sobre `analytics` e `events` que devolve uma lista de
**sinais**: afirmações datadas, com janela e fonte, calculadas sob demanda.
Mesmas portas de sempre: `didi signals`, `get_signals`, `GET /v1/signals`,
`Client.Signals`.

### Defaults

| Tema | Default | Por quê |
| --- | --- | --- |
| Forma | `{name, value, unit, as_of, window, source, detail}` — um fato por item, sem campo de "direção" ou "força" | Evita que a forma convide a um veredito |
| Vocabulário | Nomes descrevem a **condição** (`distance_from_sma_200`, `drawdown_from_peak`, `trailing_yield_12m`). Proibidos: buy, sell, hold, bullish, bearish, oversold, overbought, strong, weak, score, rating, signal_strength | ADR-0001 regra 1 |
| Agregação | Nenhuma. Não há soma, nota ou contagem de "sinais positivos" | ADR-0001 regra 2 |
| Série base | Ajustada (modo `all`) para retornos e médias; **bruta** para yield (provento ÷ preço de mercado) e para máx/mín "como cotado" | Yield sobre preço ajustado não existe no mercado |
| Janelas | 21/63/126/252 observações (≈ 1/3/6/12 meses); 52 semanas = 252 observações | Convenção |
| `as_of` | Última observação do instrumento; `today` informado para "dias desde" e "pagamentos futuros" | Sinal datado, nunca "agora" |

### Lista inicial

| Nome | Valor | Fonte |
| --- | --- | --- |
| `last_close` | preço bruto da última observação | bruta |
| `days_since_last_observation` | dias úteis entre `as_of` e `today` | calendário |
| `return_21d` `return_63d` `return_126d` `return_252d` `return_ytd` | retorno simples da série ajustada entre a observação N atrás e `as_of` | ajustada |
| `distance_from_sma_21` `_50` `_200` | (preço ÷ SMA − 1), com a SMA no detalhe | ajustada |
| `realized_volatility_21d` `_63d` | desvio-padrão dos log-retornos × √252 na janela | ajustada |
| `drawdown_from_peak` | queda desde o máximo histórico da série ajustada, com data do pico e nº de observações desde então | ajustada |
| `distance_from_52w_high` `distance_from_52w_low` | preço bruto ÷ máx/mín de 252 obs − 1, com a data do extremo | bruta |
| `at_52w_high` `at_52w_low` | verdadeiro quando a última observação é o extremo | bruta |
| `trailing_distributions_12m` | soma dos proventos brutos confirmados com data-com nos últimos 365 dias, por unidade, e a contagem | eventos |
| `trailing_yield_12m` | `trailing_distributions_12m` ÷ `last_close` | eventos + bruta |
| `last_distribution` | último provento confirmado (data-com, ex, pagamento, valor) | eventos |
| `upcoming_payments` | pagamentos confirmados com data posterior a `today` | eventos |

Sinais sem dado suficiente (janela incompleta, sem eventos) **não aparecem**;
a resposta lista em `unavailable` o nome e o motivo.

## 3. Fora do escopo

Qualquer combinação de sinais; comparação com benchmark (UC-12); limiares
configuráveis ("avise quando…", UC-14); indicadores técnicos além de média
móvel e volatilidade.

## 4. Aceite

| Cenário | Verificável |
| --- | --- |
| Série sintética com desdobramento | `return_*` e `drawdown_from_peak` ignoram o salto; `distance_from_52w_*` usam preço bruto |
| Dividendo cadastrado há 6 meses | `trailing_yield_12m` = valor ÷ último fechamento bruto; some do sinal 365 dias depois |
| Série curta (10 obs) | `return_21d`, `distance_from_sma_*` ausentes com motivo em `unavailable` |
| Vocabulário | teste automatizado rejeita qualquer nome com termo proibido |
| MCP | assistente responde "está perto da máxima?" com `get_signals`, sem adjetivar |
