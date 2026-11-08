# Didi — Fase 9: benchmark

**Status:** defaults recomendados (valem salvo veto) · **Data:** 08/11/2026  
**Base:** [CASOS-DE-USO.md](CASOS-DE-USO.md) UC-12, [PRD-F7](PRD-F7-INTEGRACAO.md).

## 1. Problema

"PETR4 rendeu +297 %" não diz nada sem "…e o IBOV? e o CDI?". Hoje o Didi
não tem nenhuma série de referência, então nem o assistente nem a
plataforma conseguem responder "bateu o mercado?" ou calcular beta.

## 2. Solução

Duas famílias de benchmark, sem nova dependência do site da B3:

1. **Taxas do Banco Central** (SGS, dados abertos, JSON): CDI diário
   (série 12) como índice acumulado. Selic (11) e IPCA (433) ficam prontos
   na mesma tubulação para a fase seguinte.
2. **ETFs da própria base** como proxy de índice: BOVA11 (Ibovespa),
   SMAL11 (Small Caps), IVVB11 (S&P 500 em reais), já em `observations`
   (BDI 14), com série ajustada como qualquer ticker.

`didi compare TICKER --benchmark BOVA11|CDI|<ticker>` alinha as duas séries
nas datas comuns e devolve retorno e risco de cada perna, excesso, beta e
correlação. Mesmas portas: tool MCP `compare_with_benchmark`,
`GET /v1/compare`, `Client.Compare`.

### Defaults

| Tema | Default | Por quê |
| --- | --- | --- |
| Índice Ibovespa | **BOVA11** (ETF), declarado como proxy | O COTAHIST não traz índices e a B3 veda coleta automatizada; o ETF está na base com proveniência. Difere do índice pela taxa de administração (~0,1 % a.a.) e pelo tracking |
| CDI | Índice acumulado `Π(1 + taxa_dia/100)` com as taxas do SGS 12; valor em t inclui a taxa de t | Convenção: aplicar no fechamento de *a* rende as taxas de *a+1 … b* = `idx_b / idx_a` |
| Alinhamento | Interseção de datas; exige ≥ 2 datas comuns; declara `observations` e o período efetivo | Nunca interpolar |
| Perna do ativo | Série ajustada (modo `all`) por default; `source=raw` disponível | Comparar preço bruto com índice total é errado por construção |
| Beta / correlação | Sobre retornos diários simples das datas alinhadas; beta = cov/var | Convenção |
| Taxas | Opt-in: `didi update --rates` (ou `didi rates update`); cliente sequencial com `User-Agent` | Mesmo padrão de rede do projeto |
| Valores | Taxas guardadas como inteiro com 8 casas (a fonte publica 6); nunca sobrescritas: mesma data com valor diferente conta como conflito e o existente vale | PRD §6 |
| Originais | Payload JSON do BCB preservado em `originals/bcb/` por SHA-256 | Reprodutibilidade |

## 3. Requisitos

- **RF-25** Importar série SGS para `reference_series` (idempotente por
  SHA-256 do payload; incremental a partir da última data).
- **RF-26** Índice CDI acumulado entre duas datas.
- **RF-27** Comparação: para ativo e benchmark, resumo de cada perna
  (retorno total, CAGR, volatilidade, drawdown máximo), excesso de retorno
  (diferença e relativo), excesso de CAGR, beta, correlação; notas
  declarando proxy e método.
- **RF-28** `didi status` e `get_coverage` mostram a cobertura das séries de
  referência.

## 4. Aceite

| Cenário | Verificável |
| --- | --- |
| Importar CDI real 2021→hoje | ~1.470 pontos; reimportar é `noop`; índice de 2024-01-02 a 2024-12-30 ≈ +10,9 % (CDI de 2024) |
| Comparar com taxas sintéticas conhecidas | excesso e beta calculáveis à mão em série curta |
| Benchmark desconhecido | erro explícito; ticker inexistente → "not in the base" |
| Datas sem interseção | erro "fewer than 2 common dates" |
| MCP | assistente responde "PETR4 bateu o IBOV e o CDI desde 2023?" com `compare_with_benchmark`, citando que BOVA11 é proxy |

## 5. Fora do escopo

Alfa de Jensen com taxa livre de risco; carteiras; índices oficiais da B3.

## 6. Retorno real (IPCA) — entregue em 08/11/2026

`didi real TICKER`, `get_real_return`, `GET /v1/real`, `Client.RealReturn`.

| Tema | Default | Por quê |
| --- | --- | --- |
| Fórmula | `real = (1 + nominal) / (1 + IPCA acumulado) − 1`; CAGR real por anos civis | Convenção |
| Meses inteiros | IPCA acumulado do **mês seguinte ao de `from`** até o **mês de `to`**; janela dentro de um único mês tem inflação zero | O IPCA é mensal; nunca interpolar dentro do mês (PRD §6) |
| Publicação | Se `to` cai num mês ainda não publicado, a janela nominal é **recortada** para o último dia do último mês publicado e `clipped` é declarado | Melhor um período menor e certo |
| Lacunas | Mês faltando na série entre os extremos → erro, não pulo silencioso | Idem |
| Série | IPCA (SGS 433) por default; `didi rates update` passa a baixar CDI e IPCA | Tubulação da F9 |

Aceite verificado: janela cortada em 30/09/2026 (IPCA de out/2026 não
publicado); PETR4 desde 02/01/2023 nominal +329,7 % → real +263,4 % com
IPCA acumulado de 18,24 % em 44 meses; BOVA11 +79,4 % → +51,7 %; roteiro MCP
com uma chamada de `get_real_return`, declarando recorte e meses.
