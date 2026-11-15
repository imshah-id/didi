# Didi — Fase 7: indicadores e integração com a plataforma

**Status:** rascunho com defaults recomendados (valem salvo veto)  
**Data:** 08/11/2026  
**Base:** [PRD.md](PRD.md) (MVP), [PRD-F6-EVENTOS.md](PRD-F6-EVENTOS.md)
(série ajustada), [ROADMAP.md](ROADMAP.md) (Fase 7).

## 1. Problema

A base tem cotações brutas, eventos e série ajustada, mas só é acessível por
CLI e MCP. A plataforma de investimentos (ainda não desenhada) precisa de um
ponto de acesso estável, e qualquer análise — "quanto rendeu", "qual a
volatilidade", "qual o drawdown" — hoje exige que o consumidor baixe a série
inteira e calcule por conta própria, cada um do seu jeito.

## 2. Objetivo e solução proposta

1. **Camada de indicadores** no núcleo, com uma única interpretação:
   retornos (simples e logarítmicos, acumulado, CAGR), volatilidade
   anualizada, máximo drawdown, máxima/mínima do período, médias móveis
   simples e exponenciais, e a série de drawdown. Calculada sob demanda sobre
   a **série ajustada** (default) ou a bruta, sempre dizendo qual.
2. **Pacote Go importável** `pkg/didi`: fachada fina sobre os serviços do
   núcleo, com tipos reexportados, para a plataforma rodar no mesmo processo
   sem passar por protocolo.
3. **API HTTP JSON local** `didi serve`: as mesmas operações do MCP e os
   indicadores em `/v1/...`, só em `127.0.0.1`, sem autenticação, somente
   leitura — para consumidores em outra linguagem ou outro processo.
4. **Tool MCP `get_indicators`**: o assistente responde "quanto rendeu" sem
   baixar a série.

### Defaults recomendados

| Tema | Default | Por quê |
| --- | --- | --- |
| Série base dos indicadores | **Ajustada, modo `all`** (eventos sobre ações + proventos brutos), com `source=raw` e `mode=stock` disponíveis | É a única série em que "retorno" faz sentido; a resposta declara `source`, `events_used` e trechos não ajustáveis |
| Representação numérica | Indicadores em `float64`, formatados com casas fixas, **nunca persistidos** | São derivados estatísticos, não valores monetários da fonte; PRD §6 continua valendo para o que está no banco |
| Anualização | 252 pregões; CAGR por anos civis (dias/365,25) | Convenção brasileira de mercado |
| Volatilidade | Desvio-padrão amostral dos log-retornos diários × √252 | Convenção de mercado; janela móvel opcional |
| Médias móveis | SMA e EMA, janelas default 21/50/200; EMA com α = 2/(n+1) e semente na SMA inicial | Convenção |
| Instrumento | Exige **um** instrumento; se o ticker tem mais de um (BDI), responde erro listando-os | Misturar lote padrão e fracionário num indicador seria silenciosamente errado |
| Trechos não ajustáveis | Indicadores cobrem só o trecho ajustável mais recente; a resposta declara o recorte | Melhor um período menor e certo que um maior e errado |
| HTTP | `127.0.0.1:8777`, GET + query string, JSON, cabeçalho `X-Didi-Revision`, erros `{error, code}`, sem autenticação, sem escrita | Uso pessoal local; a plataforma futura decide se expõe |
| Versionamento | `pkg/didi` segue SemVer do módulo a partir de `v0.4.0`; HTTP em `/v1`; mudanças incompatíveis exigem `v2`/`/v2` | Previsibilidade para a plataforma |
| DuckDB/Parquet | **Não** nesta fase | Consultas de série em ~10 ms; sem gargalo medido |

## 3. Requisitos funcionais

### RF-21 — Indicadores

Para um instrumento e intervalo, devolver: datas efetivas e nº de
observações; primeiro e último preço; retorno total e CAGR; volatilidade
anualizada; máximo drawdown com datas de pico e vale; máxima e mínima com
datas; opcionalmente a série móvel (data, preço, retorno diário, SMA/EMA por
janela, volatilidade móvel, drawdown corrente). Declarar `source`,
`revision`, eventos aplicados e recorte por não ajustabilidade.

### RF-22 — Pacote Go

`pkg/didi`: `Open(dir)`, `Close()`, e métodos `SearchInstruments`,
`History`, `Adjusted`, `Latest`, `Coverage`, `Events`, `Indicators`,
`Status`, com os mesmos parâmetros e resultados do núcleo. Sem rede, sem
escrita (as operações de administração continuam na CLI).

### RF-23 — API HTTP local

`didi serve [--addr 127.0.0.1:8777]`. Rotas `GET /v1/status`,
`/v1/instruments`, `/v1/history`, `/v1/adjusted`, `/v1/latest`,
`/v1/coverage`, `/v1/events`, `/v1/imports`, `/v1/indicators`; `GET /v1`
lista as rotas e parâmetros. Mesmos cursores e limites das tools MCP.
Recusa endereços fora de loopback sem `--allow-remote`.

### RF-24 — MCP

`get_indicators` com os avisos: série derivada, revisão, não é retorno
total líquido, trecho efetivamente coberto.

## 4. Critérios de aceite

| Cenário | Resultado verificável |
| --- | --- |
| Série sintética com desdobramento | Retorno total ignora o salto; CAGR, volatilidade e drawdown calculados sobre a ajustada |
| Mesmos dados em raw e adjusted | `source` difere e os números diferem exatamente pelo fator |
| Ticker com dois BDI | Erro listando os instrumentos |
| Trecho não ajustável no início | Recorte declarado; indicadores sobre o trecho válido |
| HTTP | Cada rota responde JSON igual ao do núcleo; `X-Didi-Revision`; erro 400 em parâmetro inválido, 404 em ticker desconhecido só onde o núcleo diz "inexistente" |
| `pkg/didi` | Um programa externo compila contra o pacote e lê PETR4 |
| MCP | Assistente responde "quanto rendeu PETR4 desde 2023" com `get_indicators`, uma chamada, citando fonte, eventos e recorte |

## 5. Fora do escopo

Backtests, carteiras, benchmark (CDI/IBOV), indicadores técnicos além de
médias móveis, autenticação, escrita via HTTP/pacote, gRPC.
