# Didi — casos de uso

**Data:** 08/11/2026 · **Base:** v0.4.0 (F1–F7 entregues)

Três consumidores: o **investidor** (você, pela CLI), o **assistente**
(Claude via MCP) e a **plataforma** (código Go ou HTTP). Cada caso diz o que
se quer, como se faz hoje, o que o Didi garante e o que ainda não cobre.
Os marcados **◐** dependem de trabalho futuro.

---

## A. Manter a base viva

### UC-01 — Atualizar a base no fim do dia

**Quem:** investidor. **Quer:** ter o pregão de hoje e os proventos novos sem pensar.

```sh
didi update --download --events && didi events dedup && didi status
```

**Garante:** baixa só os dias úteis que faltam (e retenta os últimos 10 dias
sem observação, para arquivo publicado com atraso); importa só documentos
CVM novos; nada parcial fica visível; feriado é "não disponível", não erro.
**Falta:** agendamento (cron é seu); aviso ativo de defasagem (`status` mostra,
mas não avisa).

### UC-02 — Reconstruir a base do zero numa máquina nova

**Quem:** investidor. **Quer:** mesma base em outro computador, ou depois de
um desastre.

```sh
didi backup /Volumes/externo/didi-2026-11-08      # na origem
didi --data /Volumes/externo/didi-2026-11-08 coverage   # a cópia já é uma base
```

**Garante:** `VACUUM INTO` consistente mesmo com WAL aberto; originais
(COTAHIST e PDFs da CVM) viajam juntos; a cópia aceita novas cargas.
**Falta:** nada essencial. Reimportar os ZIPs de `originals/` em outra base
também funciona (hash → noop).

### UC-03 — Ser avisado quando a fonte se contradiz

**Quem:** investidor. **Quer:** saber se a B3 republicou um anual com valores
diferentes, ou se a CVM reapresentou um provento.

```sh
didi imports            # coluna CONFLICT/OPEN
didi conflicts --import 7
didi resolve --import 7 --accept-incoming --reason "B3 republicou o anual com correções"
didi events list PETR4 --all   # cancelado + superseded_by mostram a reapresentação
```

**Garante:** valor existente nunca é sobrescrito em silêncio; toda resolução
exige motivo e vai para a trilha; reapresentação da CVM cancela a versão
anterior com ponteiro. **Falta:** nada observado em um ano de dados
(zero conflitos de cotação até agora).

---

## B. Responder perguntas de investimento

### UC-04 — "Quanto rendeu X de tal data até hoje?"

**Quem:** investidor ou assistente. **Quer:** um número honesto, com a
diferença entre preço e preço + proventos explícita.

```sh
didi indicators PETR4 --from 2023-01-01              # ajustado (default)
didi indicators PETR4 --from 2023-01-01 --source raw
```
MCP: `get_indicators{codneg, from, source}` — uma chamada por série.

**Garante:** duas respostas lado a lado (bruto vs ajustado), CAGR,
volatilidade, drawdown; declara `covered`, `events_used`, `revision`; avisa
que ajustado ≠ retorno líquido. **Falta ◐:** retorno líquido de IR/JCP;
reinvestimento; comparação com CDI/IBOV (UC-12).

### UC-05 — "Qual o risco desse papel?"

**Quem:** investidor. **Quer:** volatilidade, pior queda, dias extremos —
antes de decidir tamanho de posição.

```sh
didi indicators VALE3 --from 2021-01-01 --rolling --windows 21,50,200
```

**Garante:** vol anualizada (√252), drawdown máximo com pico e vale, melhor e
pior dia, médias móveis e vol móvel por dia. **Falta ◐:** beta/correlação
contra um índice; VaR; tudo isso precisa de um benchmark na base.

### UC-06 — "Esse salto de preço foi evento corporativo ou mercado?"

**Quem:** investidor. **Quer:** não confundir um desdobramento com uma
queda de 90 %.

```sh
didi events detect MGLU3
didi events list MGLU3 --all
didi adjusted MGLU3 --from 2024-05-20 --to 2024-05-30 --mode stock
```

**Garante:** o detector só **propõe** (MGLU3 10:1, WEGE3 1:2, BBAS3 1:2 foram
achados assim); nada entra no ajuste sem `confirm --reason`; a série ajustada
mostra continuidade na data ex. **Falta:** bonificações < 20 % ficam abaixo
do limiar (cadastro manual, como a de 5 % da MGLU3); documentos da CVM da
mesma janela ainda não são anexados à proposta (RF-14 parcial).

### UC-07 — "Que proventos esse papel pagou e quando?"

**Quem:** investidor, assistente. **Quer:** calendário de dividendos/JCP com
data-com, ex e pagamento, para caixa e IR.

```sh
didi events list ITSA4 --from 2025-01-01
```
MCP: `get_corporate_events{codneg, from}`.

**Garante:** valor bruto por unidade (11 casas), data-com da CVM, data ex
derivada do calendário real de pregões (marcada), parcelas no detalhe,
proveniência (protocolo/versão/linha do PDF). **Falta ◐:** subtipo
dividendo × JCP só quando o documento vinculado é inequívoco (quase nunca);
para IR o usuário ainda precisa olhar o aviso da companhia.

### UC-08 — "O que existe na base? Posso confiar para esse período?"

**Quem:** assistente, principalmente. **Quer:** não inventar dados.

MCP: `get_coverage{codneg}` → cotações por ano + bloco de eventos (fontes,
status, lacunas declaradas); `search_instruments{group_by}` para "quantos
FIIs existem" sem listar 666 linhas.

**Garante:** ticker desconhecido → lista vazia explícita; "última cotação"
sempre com data; lacunas conhecidas vêm na resposta (proventos só desde
out/2022, eventos sobre ações só detector+manual, FIIs/BDRs fora).
**Falta:** nada; é o caso mais maduro.

---

## C. Construir em cima

### UC-09 — Plataforma lê a série ajustada no mesmo processo

**Quem:** plataforma (Go). **Quer:** gráfico de preço ajustado e indicadores
sem protocolo no meio.

```go
c, _ := didi.Open("")
page, _ := c.Adjusted(ctx, didi.AdjustParams{CodNeg: "PETR4", From: d2023})
ind, _ := c.Indicators(ctx, didi.IndicatorParams{CodNeg: "PETR4"})
```

**Garante:** tipos reexportados, mesmos cursores e limites do MCP, revisão
em toda resposta para cache invalidation. **Falta ◐:** escrita (importar,
confirmar eventos) só pela CLI — por decisão; notificação de mudança de
revisão (hoje é polling de `Revision()`).

### UC-10 — Front-end ou notebook em outra linguagem

**Quem:** plataforma (JS/Python). **Quer:** JSON.

```sh
didi serve        # http://127.0.0.1:8777/v1
GET /v1/indicators?codneg=PETR4&from=2023-01-01
GET /v1/adjusted?codneg=MGLU3&mode=stock&limit=500
```

**Garante:** só loopback por default; `X-Didi-Revision`; erros tipados
(`revision_changed` 409, `no_data` 404). **Falta ◐:** autenticação e TLS se
um dia sair da máquina (fora do escopo até aqui); OpenAPI formal (hoje só
`GET /v1` descritivo); CORS para um front local em outra porta.

### UC-11 — Exportar para planilha

**Quem:** investidor. **Quer:** a série ajustada no Excel/Sheets.

```sh
didi --csv --locale br adjusted PETR4 --from 2024-01-01 --all > petr4.csv
didi --csv events list PETR4 --from 2024-01-01 > proventos.csv
curl 'http://127.0.0.1:8777/v1/history?codneg=PETR4&format=csv&locale=br'
```

**Garante:** CSV com os mesmos campos e a mesma precisão do JSON (valores
exatos como texto, datas ISO); dialeto `br` (`;` e vírgula decimal) abre no
Excel/Sheets em português sem assistente de importação; disponível na CLI
(`query`, `adjusted`, `latest`, `events list`, `indicators --rolling`,
`signals`) e na API HTTP (`format=csv`). **Falta:** nada essencial
(entregue em 08/11/2026).

---

## D. Próximos casos que o roadmap ainda não cobre

### UC-12 ◐ — Comparar com um benchmark

"PETR4 bateu o IBOV? E o CDI?" Precisa de séries de índice (IBOV está no
COTAHIST? não — índices vêm de outro arquivo da B3) e de uma série de CDI
(Banco Central, API pública). Habilita beta, alfa, retorno relativo.

### UC-13 ◐ — Carteira

"Minha carteira rendeu quanto?" Precisa de um modelo de posições/aportes
(entrada manual ou CSV da corretora) e de retorno ponderado por tempo e por
dinheiro. É o caso que transforma o Didi de base em plataforma — e o que
mais depende de decisões de produto (modelo de custódia, custos, IR).
**PRD escrito em 08/11/2026** ([PRD-F11-CARTEIRA.md](PRD-F11-CARTEIRA.md)):
movimentações como fatos, posição/caixa/rentabilidade derivadas, custo
médio, caixa implícito, imposto fora do cálculo;
[ADR-0002](adr/0002-carteira-custo-caixa-imposto.md) aceita no mesmo dia.

### UC-14 ◐ — Alertas

"Me avise quando VALE3 cair 10 % do topo" ou "quando sair provento de ITSA4".
Precisa de um estado de regras + execução agendada; com `didi update` já
rodando diariamente, é uma camada fina.

### UC-15 ◐ — FIIs

666 séries na base, zero eventos. **Estudo feito em 08/11/2026**
([FII-RENDIMENTOS.md](FII-RENDIMENTOS.md)): o informe mensal da CVM tem o
ISIN mas não o rendimento por cota (derivações concordam em 6 % dos
fundo-meses); o dado certo está no Fundos.NET, fora dos dados abertos e em
domínio da B3. Decisão proposta: não estender a F6 aos FIIs; entregar
rendimentos **manuais por CSV** (F6.2) e revisitar quando a CVM abrir o
Informe de Rendimentos.

### UC-16 ◐ — Troca de ticker / reorganização societária

Mesma companhia, códigos diferentes ao longo do tempo. O mecanismo de
proposta + confirmação do detector serve de molde; a fonte (FCA
`valor_mobiliario`) também fecharia o RF-20 (FRE → ISIN).

---

## Como ler isto

- UC-01 a UC-11 funcionam hoje, com as ressalvas marcadas.
- UC-12 a UC-16 são candidatos a F8+; a ordem sugerida é **12 → 11 → 15 →
  13 → 14 → 16**: benchmark e CSV são baratos e multiplicam o valor dos
  indicadores; FIIs são 16 % dos instrumentos; carteira é a maior decisão
  de produto e merece PRD próprio antes de qualquer código.
