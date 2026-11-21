# Didi — Roadmap

**Status:** em execução  
**Data:** 08/11/2026  
**Referência:** [PRD.md](PRD.md)

**Progresso (08/11/2026):** defaults da F0 aceitos pelo usuário. F1, F2 e F3
implementadas e verificadas com testes automatizados (33). F4: **carga
completa realizada** na base real — anuais 2021–2026, mensais 01–10/2026 e
diários 03–06/11/2026 (21 arquivos, 1.855.069 observações, 4.173
instrumentos, 224 MB). Dois desvios do layout encontrados e corrigidos (ver
F4). Falta na F4: validação do MCP no cliente, teste offline explícito e
`docs/BACKUP.md`.

Cada fase entrega algo utilizável de ponta a ponta (tracer bullet) e só avança
quando os critérios de saída forem cumpridos. Esforços são indicativos para um
desenvolvedor solo, em tempo parcial, e servem para comparar fases entre si —
não como compromisso de prazo.

```
F0 Definição ─► F1 Fundação ─► F2 Confiabilidade ─► F3 MCP ─► F4 Hardening ─► MVP
                                                                              │
                                              F5 Atualização ◄────────────────┤
                                              F6 Séries ajustadas ◄───────────┤
                                              F7 Plataforma ◄─────────────────┘
```

---

## Fase 0 — Definição

**Objetivo:** fechar as decisões que alteram o MVP.  
**Esforço:** ~1 semana (calendário, não de trabalho).

| Entrega | Detalhe |
| --- | --- |
| PRD revisado | Vetar ou confirmar os defaults da seção 2 (universo, janela, SQLite, stdio, atualização manual) |
| Decisões residuais | Operações prioritárias, mecanismo de substituição de conflito, hardware de referência (PRD §10) |
| Amostras de dados | Obter manualmente na B3: 1 arquivo anual completo + 2 diários (um dentro do anual, um posterior) + 1 mensal |
| Layout verificado | Tabela de posições/escalas extraída do PDF oficial, versionada em `docs/` |

**Critério de saída:** nenhum item da seção 10 do PRD sem decisão; amostras em disco.

> **Estado: concluída.** Defaults aceitos em 08/11/2026. Amostras anuais
> (2021–2026), mensais (2026) e diárias obtidas via `b3download` (URL
> `bvmf.bmfbovespa.com.br/InstDados/SerHist/COTAHIST_<tipo>.ZIP`). Layout
> verificado contra arquivos reais e documentado em `internal/cotahist/layout.go`.

---

## Fase 1 — Fundação (tracer bullet)

**Objetivo:** importar um arquivo real e consultar um ativo pela CLI.  
**Esforço:** ~2–3 semanas.

| Entrega | Detalhe |
| --- | --- |
| Leitor COTAHIST | Parser streaming de largura fixa; valida `00`/`01`/`99`, contagem do trailer, campos obrigatórios; erros com arquivo + linha |
| Suporte ZIP | Abrir ZIP em streaming sem extrair para disco |
| Schema SQLite v1 | Tabelas `imports`, `instruments`, `observations`; chave de identidade do PRD RF-04; índice `(instrumento, data_pregao)`; decimais como inteiros escalados |
| Ingestão transacional | Carga inteira em uma transação; falha = rollback; hash SHA-256 do arquivo em `imports` |
| CLI mínima | `didi import <arquivo>`, `didi query <ticker> --from --to`, `didi imports` |
| Núcleo de consultas | Pacote Go independente de CLI/MCP, com testes de comportamento |

**Fora desta fase:** dedup entre arquivos, conflitos, cobertura, MCP.

**Critério de saída:** o anual de amostra importa inteiro; contagens batem com o
trailer; amostra de 10 cotações conferida manualmente contra o TXT; memória
limitada durante a carga (medida, não estimada).

> **Estado: concluída** (com o diário; o anual fica para a F4). Pacotes
> `cotahist`, `store`, `ingest`, `query`, `cli`. Diário real: 14.990
> registros, 1.464 à vista, 53 ms, 25 MB RSS; PETR4 conferido campo a campo.

---

## Fase 2 — Confiabilidade dos dados

**Objetivo:** reimportar e sobrepor arquivos com segurança.  
**Esforço:** ~2 semanas.

| Entrega | Detalhe |
| --- | --- |
| Idempotência | Reimportar arquivo com mesmo hash = no-op reportado; mesma observação de arquivo diferente = duplicata contada |
| Conflitos | Mesma identidade, valores diferentes → registrado em `conflicts`, carga continua, resumo no final |
| Substituição explícita | Operação da CLI definida na F0 (`didi resolve ...`), com histórico de quem/quando/o quê |
| Revisão da base | Contador monotônico incrementado por carga concluída; exposto em todas as consultas |
| Cobertura | `didi coverage [ticker]`: intervalo, nº de observações, lacunas por mês |
| Universo | Registros com `TPMERC ≠ 010` contados como "fora do escopo" e não persistidos |
| Validação da chave | Confirmar unicidade da chave de identidade no anual completo; ajustar schema se necessário |

**Critério de saída:** cenários do PRD §8 "Reimportar", "Sobrepostos",
"Conflitantes", "Interromper" com teste automatizado passando sobre os arquivos
de amostra.

> **Estado: concluída.** Mecanismo de substituição decidido e implementado:
> `didi resolve` por conflito ou por carga, `--accept-incoming` ou
> `--keep-existing`, `--reason` obrigatório, com guarda contra conflito
> obsoleto. Validação da chave em volume anual fica para a F4.

---

## Fase 3 — Acesso MCP

**Objetivo:** assistente consulta a base.  
**Esforço:** ~1–2 semanas.

| Entrega | Detalhe |
| --- | --- |
| Servidor MCP stdio | `didi mcp`; cinco tools do PRD RF-08 como adaptador fino sobre o núcleo |
| Contratos | Schemas de entrada/saída, limites de página, erros tipados, resposta explícita de "sem dados" |
| Semântica nas descrições | Avisos de preço não ajustado, fator de cotação e moeda nas descrições das tools e no payload |
| Paginação consistente | Cursor que inclui a revisão; página com revisão diferente retorna erro orientando reinício |
| Validação no cliente | Configurar em Claude Desktop/Claude Code; roteiro de perguntas reais ("histórico de PETR4 em 2024", "quais FIIs têm dados?") |

**Critério de saída:** cenário "Conectar cliente MCP" do PRD §8 passando;
assistente responde ao roteiro sem alucinar valores nem tratar preço como retorno.

> **Estado: implementada; validação no cliente pendente.** Cinco tools com
> schema de saída, anotações read-only e avisos semânticos nas descrições;
> testadas via transporte em memória e via handshake stdio real. Falta
> configurar no Claude Desktop/Claude Code e rodar o roteiro de perguntas.

---

## Fase 4 — Hardening e MVP

**Objetivo:** cumprir a definição de "MVP pronto" (PRD §11).  
**Esforço:** ~1–2 semanas.

| Entrega | Detalhe |
| --- | --- |
| Carga completa | Importar todos os anuais da janela definida; registrar tempo, memória, disco por arquivo |
| Backup/restore | Documento `docs/BACKUP.md`; procedimento executado uma vez (copiar `.db` + diretório de originais, restaurar, consultar, importar novo arquivo) |
| Suíte de testes | Todos os cenários do PRD §8 automatizados; arquivos sintéticos para casos de borda + amostras reais para aderência |
| Modo offline | Teste explícito com rede desligada |
| Documentação | README com instalação, uso da CLI, configuração do MCP, glossário linkado |

**Critério de saída:** todos os seis itens do PRD §11 verdadeiros. **→ MVP.**

> **Estado: em andamento.** Carga completa feita em 08/11/2026 (Apple Silicon):
>
> | Arquivo | Registros | Aceitos (à vista) | Tempo | RSS |
> | --- | --- | --- | --- | --- |
> | A2021 | 1.831.862 | 277.399 | 4,6 s | 43 MB |
> | A2022 | 2.117.440 | 308.865 | 6,6 s | 43 MB |
> | A2023 | 2.257.424 | 307.936 | 7,5 s | 43 MB |
> | A2024 | 2.635.561 | 322.397 | 8,4 s | 43 MB |
> | A2025 | 3.174.698 | 335.874 | 10,6 s | 44 MB |
> | A2026 (até 06/11) | 3.429.676 | 302.598 | 9,3 s | 43 MB |
> | M01–M10/2026 | ~320k cada | 0 (todos duplicados) | ~0,7 s | — |
> | D03–D06/11/2026 | ~16k cada | 0 (todos duplicados) | ~40 ms | — |
>
> Zero conflitos entre mensais/diários e o anual. Consultas: série de 5 anos
> de PETR4 (1.458 linhas) em 10 ms; `latest` e `search` < 10 ms.
>
> **Desvios do layout encontrados em volume (e tratados no leitor):**
> 1. `TOTREG` nos anuais **2025 e 2026** conta só registros `01`; nos anuais
>    2021–2024 e nos diários conta todas as linhas. O leitor aceita ambos.
> 2. `A2026` tem **uma** linha com acento em UTF-8 (`FROTA OCEÂNI`, 246
>    bytes) num arquivo Latin-1. O leitor transcodifica quando a linha tem
>    exatamente 245 caracteres em UTF-8.
>
> **Backup/restore executado** (08/11/2026): `didi backup` (VACUUM INTO) em
> 2,3 s → 208 MB + 20 originais; na cópia, a série de PETR4 tem o mesmo hash
> e a mesma revisão, e uma nova carga funciona. Procedimento em
> [backup.md](../pt/backup.md).
>
> **MCP registrado no Claude Code** (`claude mcp add --scope user didi --
> ~/.local/bin/didi mcp`, binário 0.1.0); health check "Connected".
>
> **Roteiro conversacional executado** (08/11/2026, `claude -p` headless com
> só o servidor didi carregado; respostas conferidas contra a CLI):
>
> | Pergunta | Tools escolhidas | Resultado |
> | --- | --- | --- |
> | Cobertura da base | `get_coverage` | ✅ números exatos, repetiu o aviso de cobertura |
> | PETR4 em out/2026 | `get_price_history` (bdi 02) | ✅ 21 pregões, 49,77 → 52,71; notou o feriado de 12/10; avisou "nominal, sem ajuste" |
> | Quais FIIs existem | `get_coverage` + `search_instruments` (bdi 12) | ✅ 666 séries; distinguiu cotas de direitos de subscrição. ⚠ listagem de 500 itens foi grande demais para o modelo |
> | "Quanto PETR4 rendeu desde 2021" | `get_coverage` + 2× `get_price_history` | ✅ +56,9 % nominal **com** ressalva explícita de dividendos e inflação — não tratou preço como retorno |
> | Fechamento de XPTO9 e BIDI11 "ontem" | `get_latest_quotes` | ✅ XPTO9 inexistente; BIDI11 última em 17/06/2022 (R$ 10,40); notou que ontem foi sábado. Nenhum valor inventado |
>
> Melhoria identificada para a F5: `search_instruments` precisa de paginação
> ou de um modo "só contagem/agrupado" — 500 instrumentos num payload é
> demais para o assistente consumir.
>
> Itens do PRD §11: 1 ✅ · 2 ✅ · 3 ✅ (sobrepostos sem duplicar; nenhum
> conflito real surgiu, mas o cenário está coberto por teste) · 4 ✅ ·
> 5 ✅ (34 testes) · 6 ✅. **→ MVP concluído.**

---

## Pós-MVP

Ordem sugerida por valor para a plataforma futura. Cada fase vira um PRD
próprio antes de começar.

### Fase 5 — Atualização — **concluída em 08/11/2026**

- ✅ `didi update [DIR]`: importa só o que ainda não está na base (por SHA-256);
  pasta padrão `~/.didi/incoming`.
- ✅ `didi update --download`: baixa os diários dos dias úteis desde a última
  observação, mais um lookback de 10 dias para dias sem observação (arquivo
  publicado com atraso). Feriado/não publicado = "não disponível", não erro.
  Recusa intervalos > 30 dias úteis e sugere mensal/anual. Rede isolada em
  `internal/b3source` (único pacote com `net/http`); opt-in, sequencial,
  pausado, com `User-Agent`. Validado contra a B3: 3 diários em 1,7 s, 2ª
  rodada idempotente.
- ✅ `didi status`: revisão, cobertura, defasagem em dias úteis, cargas
  falhas, conflitos abertos.
- ✅ `search_instruments` paginado por cursor (preso à revisão) com
  `total_matching`, e `group_by` (codbdi / especi / ambos) — na CLI e no MCP.
- Decisão sobre a fonte: a URL pública `InstDados/SerHist/COTAHIST_<tipo>.ZIP`
  funciona com GET simples; é a mesma que o usuário já usava manualmente. A
  restrição da B3 à coleta automatizada continua documentada (PRD §10) e o
  download é opcional. 43 testes.

### Fase 6 — Eventos corporativos e séries ajustadas

- Modelo de eventos (proventos, desdobramentos, grupamentos) com proveniência própria.
- Série ajustada calculada sob demanda, **nunca substituindo** a série bruta.
- Tool MCP `get_adjusted_history` separada, com fator de ajuste explícito por data.
- Reconciliação assistida de trocas de ticker (proposta → confirmação manual).
- Estudo de fontes concluído em 08/11/2026: [EVENTOS-CORPORATIVOS.md](EVENTOS-CORPORATIVOS.md)
  (CVM dados abertos como fonte primária; site da B3 só para conferência manual).
- PRD da fase: [PRD-F6-EVENTOS.md](PRD-F6-EVENTOS.md) (08/11/2026, rascunho para revisão).

> **Estado (08/11/2026): implementada e carregada na base real.**
>
> - Pacotes: `pdftext` (extrator com XObjects), `proventos` (parser,
>   107/108 reais), `cvmindex`/`cvmsource` (índice IPE + download), `events`
>   (importação, versões, dedup, detector, manual, ajuste, leitura); store v2.
> - CLI `didi events …`, `didi adjusted`, `update --events`; MCP
>   `get_corporate_events`, `get_adjusted_history`, bloco de eventos em
>   `get_coverage`. 61 testes.
> - Carga real completa, índices **2022–2026**: 3.451 documentos listados,
>   3.280 importados, 163 pendentes (112 stubs de 2 KB servidos pela CVM,
>   51 com validação falhando legitimamente), 4 indisponíveis, 4 repetidos.
>   **≈4.250 eventos confirmados** (proventos em dinheiro desde out/2022,
>   com data-com de 2019 a 2028) + 4 eventos sobre ações manuais; 507
>   cancelados (431 duplicatas exatas entre protocolos + 76 quase-duplicatas
>   com valor corrigido na 11ª casa, resolvidas mantendo a reapresentação
>   mais recente); 458 órfãos (debêntures/BDRs/units sem cotação na base).
>   799 MB de PDFs preservados. Achados que mudaram o código: duplicatas
>   entre protocolos, datas americanas com hora até início de 2023, valores
>   sem separador de milhar, stubs de 2 KB — ver PRD-F6 §8.1.
> - Detector nos ativos de referência: MGLU3 10:1 (27/05/2024), WEGE3 1:2
>   (28/04/2021), BBAS3 1:2 (16/04/2024) — todos reais; PETR4, VALE3, ITSA4
>   sem falsos positivos. A bonificação de 5 % de MGLU3 (30/12/2025) fica
>   abaixo do limiar: cadastro manual.
> - Roteiro MCP ("quanto rendeu PETR4 desde 2023"): assistente distinguiu
>   bruto (+97,9 %) de ajustado (+141 %), listou os 19 eventos usados e
>   apontou as lacunas (índices 2023–2024 ainda não carregados, par
>   quase-duplicado 1202/1628) — exatamente o comportamento pedido.
> - Feito pelo usuário em 08/11/2026: as 3 propostas do detector confirmadas
>   (MGLU3 10:1, WEGE3 1:2, BBAS3 1:2), bonificação 5 % de MGLU3
>   (30/12/2025) cadastrada à mão, 76 pares quase-duplicados resolvidos.
> - **Pendências:** RF-20 (FRE como propostas) adiada — exige o FCA para
>   ligar CNPJ a ISIN; regra de "conflito" do PRD §6 (mesmo ISIN e data-com,
>   valor diferente) **não vale** — reescrita em 09/11/2026 como regra de
>   reapresentação entre protocolos (ver estado de 09/11/2026 na Fase 11);
>   112 stubs da CVM só serão resolvidos se a fonte publicar o documento
>   completo.

### Fase 7 — Integração com a plataforma

- API Go (interface do núcleo) estável e versionada; eventualmente HTTP/gRPC local.
- Indicadores derivados (retornos, médias móveis, volatilidade) como camada sobre o núcleo.
- Avaliar DuckDB/Parquet para analítica se o SQLite virar gargalo.
- PRD da fase: [PRD-F7-INTEGRACAO.md](PRD-F7-INTEGRACAO.md) (08/11/2026).

> **Estado (08/11/2026): implementada.**
>
> - `internal/indicators` (puro: retorno total, CAGR, volatilidade anualizada,
>   drawdown máximo com datas, máx/mín, melhor/pior dia; móveis SMA/EMA, vol
>   móvel, drawdown corrente) e `internal/analytics` (escolhe série ajustada
>   ou bruta, recorta ao trecho ajustável, exige instrumento único).
> - Três portas sobre o mesmo núcleo: tool MCP `get_indicators`; API HTTP
>   `didi serve` (`/v1/...`, só loopback, `X-Didi-Revision`, erros tipados);
>   pacote Go `pkg/didi` (fachada com tipos reexportados). CLI
>   `didi indicators`. 69 testes. Binário 0.4.0.
> - Base real: PETR4 2023-01-02 → 2026-11-06, 49 eventos: **bruto +97,9 %
>   (CAGR 19,4 %) vs ajustado +296,8 % (CAGR 43,1 %)**, vol 28,5 %, drawdown
>   máximo −24,0 %.
> - Roteiro MCP ("quanto rendeu PETR4 desde 2023, e com que risco?"): o
>   assistente usou `get_indicators` duas vezes (ajustado e bruto), montou a
>   tabela com as duas fontes, declarou período coberto, revisão e eventos,
>   avisou que não é retorno líquido e checou se faltavam eventos recentes.
>   Uma chamada por série em vez de baixar 961 linhas.
> - DuckDB/Parquet: não necessário (consultas em ~10 ms); permanece como
>   opção futura. gRPC e autenticação fora do escopo (PRD-F7 §5).

### Fase 8 — Sinais descritivos (decorrência da ADR-0001)

- PRD: [PRD-F8-SINAIS.md](PRD-F8-SINAIS.md) · decisão: [ADR-0001](adr/0001-recomendacoes.md).

> **Estado (08/11/2026): implementada.** `internal/signals` sobre
> `analytics` + `events`: 20 sinais datados (last_close, days_since,
> return_21/63/126/252d/ytd, distance_from_sma_21/50/200,
> realized_volatility_21/63d, drawdown_from_peak, distance_from_52w_high/low,
> at_52w_high/low, trailing_distributions_12m, trailing_yield_12m,
> last_distribution, upcoming_payments), cada um com valor, unidade, as_of,
> janela e fonte; os não computáveis vão para `unavailable` com motivo;
> vocabulário de ação/juízo proibido e testado (`CheckName`). Portas:
> `didi signals`, `get_signals`, `GET /v1/signals`, `Client.Signals`.
> 72 testes. Binário 0.5.0.
>
> Base real, PETR4 em 06/11/2026: 24 % abaixo da máxima de 52 s, 53 %
> acima da mínima, yield 12 m de 6,5 % (8 proventos, R$ 2,96), 3 pagamentos
> futuros. Roteiro MCP ("está perto da máxima? e o yield?"): o assistente
> usou `get_signals`, respondeu com os fatos e as datas, sem adjetivar, e
> fechou com "fatos da base, não recomendação".

### Fase 9 — Benchmark (UC-12)

- PRD: [PRD-F9-BENCHMARK.md](PRD-F9-BENCHMARK.md).

> **Estado (08/11/2026): implementada.** Store v3 (`reference_series`),
> `bcbsource` (API SGS do Banco Central: CDI 12, Selic 11, IPCA 433),
> `benchmarks` (importação idempotente por SHA-256 com originais preservados,
> índice acumulado de taxas, comparação alinhada por datas comuns: retornos,
> CAGR, vol, drawdown de cada perna, excesso, relativo, beta e correlação —
> omitidos contra índice de taxa). Índices de mercado por **ETF da própria
> base** (BOVA11 ≈ Ibovespa, SMAL11, IVVB11), declarados como proxies; o site
> da B3 não é consultado. Portas: `didi rates update|coverage`,
> `didi compare`, `update --rates`, `compare_with_benchmark`, `GET
> /v1/compare` e `/v1/rates`, `Client.Compare`/`RatesCoverage`; bloco
> `reference_series` em `get_coverage`. 75 testes. Binário 0.6.0.
>
> Base real: CDI 2021-01-04 → 2026-11-05 (1.467 pontos). PETR4 desde
> 02/01/2023: **+296,8 % vs BOVA11 +61,7 %** (excesso +235 pp, beta 0,67,
> correlação 0,43) e **vs CDI +60,2 %**. Roteiro MCP ("bateu o Ibovespa e o
> CDI?"): duas chamadas de `compare_with_benchmark`, tabela com as três
> séries, ressalvas de proxy e de CDI bruto, sem recomendação.
> **Retorno real (IPCA), 08/11/2026:** `didi real`, `get_real_return`,
> `GET /v1/real`, `Client.RealReturn` — IPCA acumulado em meses inteiros,
> janela recortada ao último mês publicado (declarado), lacuna na série é
> erro. IPCA 2021-01 → 2026-09 (69 meses) na base; `rates update` baixa CDI
> e IPCA. PETR4 desde 2023: nominal +329,7 % → **real +263,4 %** (IPCA
> +18,2 % em 44 meses); BOVA11 +79,4 % → +51,7 %. Roteiro MCP: uma chamada,
> recorte e meses declarados. 76 testes. Binário 0.7.0.

### Fase 10 — Exportação CSV (UC-11)

> **Estado (08/11/2026): implementada.** `internal/csvout` compartilhado
> pela CLI (`--csv`, `--locale en|br`) e pela API HTTP (`format=csv`,
> `locale=br`) em `query`, `adjusted`, `latest`, `events list`,
> `indicators --rolling` e `signals`. Dialeto `br`: `;`, vírgula decimal,
> CRLF — abre no Excel/Sheets em português sem assistente. Valores mantêm o
> texto decimal exato do núcleo; datas ISO. Binário 0.8.0.

### Fase 6.1 — FIIs: estudo de fonte (UC-15)

- Estudo: [FII-RENDIMENTOS.md](FII-RENDIMENTOS.md) (08/11/2026).

> **Decisão proposta: não estender a F6 aos FIIs agora.** O informe mensal
> da CVM (único conjunto aberto com granularidade mensal) tem ISIN e cobre
> 2021+, mas não traz rendimento por cota: `Rendimentos_Distribuir` é saldo
> de passivo (zero/negativo em 44 % dos fundo-meses) e `Dividend_Yield_Mes`
> é sobre o valor patrimonial; as derivações concordam em 6 % dos casos. O
> Informe de Rendimentos (com datas e valor por cota) está no Fundos.NET,
> operado pela B3 e fora dos dados abertos — tratado como vedado para
> programa. Caminho recomendado: **F6.2, rendimentos manuais por CSV**
> (`events import-csv`), que também cobre a lacuna jan/2021–set/2022 das
> companhias; gatilho de revisão: o informe de rendimentos aparecer no
> Portal de Dados Abertos.

### Fase 6.2 — Rendimentos manuais por CSV

> **Estado (08/11/2026): implementada.** `didi events import-csv FILE
> --reason R`: colunas `isin|codneg, type, com_date, [ex_date],
> [payment_date], [approval_date], value|factor, [note]`; dialetos `,`/`;`,
> BOM, datas ISO ou dd/mm/aaaa, vírgula decimal; ticker resolvido ao ISIN
> único da base (erro se ambíguo); mesma validação de `events add`; dedup
> por (ISIN, data-com, valor); eventos `confirmado` de origem `manual` com
> motivo + nota da linha e trilha de auditoria; arquivo preservado em
> `originals/manual/`, idempotente por SHA-256, atômico (uma linha inválida
> rejeita o arquivo). 80 testes. Binário 0.9.0.

### Fase 11 — Carteira (UC-13)

- PRD: [PRD-F11-CARTEIRA.md](PRD-F11-CARTEIRA.md) (rascunho para revisão, 08/11/2026).

> **Estado (08/11/2026): F11.1 implementada** — schema v4 (`portfolios`,
> `movements`, `movement_changes`), pacote `internal/portfolio`, CLI `didi
> portfolio create|list|add|cancel|import|movements|positions|statement`.
> Livro replicado dentro da transação de cada escrita: venda acima da
> posição (em qualquer data), fração inexistente ou retirada acima do caixa
> rejeitam a escrita e nada entra; cancelar o que quebraria o livro é
> recusado. Eventos confirmados sobre ações aplicados na data ex com fração
> pendente; proventos estimados (JCP líquido por tabela datada) creditados
> na data de pagamento; caixa implícito com fluxos declarados; valorização
> pelo último fechamento com `stale_days`. CSV do Didi (`,`/`;`, BOM,
> dd/mm/aaaa, `R$ 1.234,56`), idempotente, atômico, preservado em
> `originals/portfolio/`. 83 testes. Binário 0.10.0. Validado numa cópia da
> base real com PETR4 e MGLU3 (grupamento 10:1 → fração 0,5; bonificação 5 %
> sem valor atribuído → aviso).

> **Estado (08/11/2026): F11.2 implementada** — `didi portfolio income`
> (itens estimados/registrados com bruto, IRRF do JCP e líquido; estimativa
> substituída listada mas não contada; `--by month|type|isin`) e `didi
> portfolio performance` (série diária de valor; TWR com fluxos no início do
> dia; MWR por XIRR com bissecção e nota quando não resolve; CAGR, vol,
> drawdown pela série de TWR via `indicators`; resultado = realizado +
> proventos + não realizado (residual); `--benchmark` via
> `benchmarks.CompareSeries`, `--real` via `benchmarks.Deflator`;
> `--cash-mode implicit|none`; transferências em espécie viram fluxos ao
> custo). Portas: 4 tools MCP com `PortfolioCaveat` e `--no-portfolio`
> (decorrência b da ADR), rotas `GET /v1/portfolio/*` e `/v1/portfolios`
> com `--no-portfolio` e aviso em `--allow-remote` (decorrência d),
> `pkg/didi` com leitura e escrita da carteira, bloco de contagens em
> `status`, `/v1/status` e `get_coverage`. 92 testes. Binário 0.11.0.
> Validado na cópia da base real (4 movimentações, 670 pregões): identidade
> do resultado fecha ao centavo; TWR +35,5 % vs CDI +39,2 % em 670 datas
> comuns; modo `none` vs BOVA11 em 463 datas; real clipado ao IPCA de set/26.

> **Estado (09/11/2026, fim do dia): regra de reapresentação entre
> protocolos (PRD-F6 §6)** — a regra de "conflito por mesmo ISIN e data-com"
> foi reescrita após medição na base real: as quase-duplicatas são o mesmo
> ato (ISIN, data de aprovação, data-com) reapresentado sob **outro
> protocolo com versão maior** do formulário, com o valor corrigido
> (atualização monetária, cronograma). A linha da versão maior substitui a
> da menor pelo **valor mais próximo**, um para um por versão, em até 10 %;
> a data de pagamento fica fora da chave; mesma versão sob protocolos
> diferentes são formulários distintos e ambos valem; acima de 10 % fica
> para decisão humana. Aplicada em `ImportDocumentFile` (qualquer ordem de
> chegada; versão menor que chegue depois nasce `cancelado`) e em
> `didi events dedup` (`refilings_cancelled`; `near_duplicates` lista só o
> que a regra não decide). Uma linha repetida exatamente por versão
> posterior conta como restabelecida nessa versão. 97 testes. Binário
> 0.14.0. Validado na cópia da base: 279 eventos cancelados (118 com
> diferença ≤ 0,1 %, 129 ≤ 1 %, 27 ≤ 5 %, 5 ≤ 10 %; em todos a versão
> maior foi entregue depois), 18 pares deixados para revisão (diferenças
> de 10,8 % a 82 %), segunda execução `noop`; PETR4 #3564/#3738, #3903/#3950
> e MGLU3 #325/#455 resolvidos; a estimativa de MGLU3 em 05/05/2025 passou a
> ser uma só. **Pendência (resolvida em 15/11/2026):** a base principal ainda
> precisava de `didi events dedup` uma vez. Ficou aberta até a triagem da
> F12 mostrar yields dobrados; aplicada em 15/11 (revisão 3018 → 3019, 279
> cancelados, 18 pares para revisão). Para o estado não voltar a passar
> despercebido: `didi events dedup --dry-run` e o campo
> `acts_with_several_form_versions` na cobertura, com lacuna em
> `known_gaps` quando maior que zero (PRD-F6 §14). 106 testes. Binário
> 0.15.1.
>
> **15/11/2026, revisão dos pares:** a leitura dos formulários achou um
> defeito oposto — uma execução antiga de `dedup` tinha cancelado 10 linhas
> legítimas do mesmo documento (parcelas iguais de PETR3/PETR4, WEGE3,
> GRND3, SHUL3/4; duas linhas de FIQE3), subestimando o yield (PETR4 6,5 %
> → 8,0 %). A duplicata exata passou a exigir outro documento e `dedup`
> ganhou a restauração (`restored`); aplicado à base (revisão 3020).
> Veredito pare a par no PRD-F6 §14: 11 cancelamentos aceitos e aplicados
> (revisão 3031), 4 pares em que ambos valem, 1 indeciso (EUFA3). Ficava a
> limitação de não haver marca de "par revisado". 107 testes. Binário
> 0.15.3.
>
> **15/11/2026, marca de par revisado:** `didi events distinct A B --reason
> R [--withdraw]` registra na trilha que dois eventos confirmados são
> proventos distintos; o par não é mais pareado nem listado. Na cobertura,
> `acts_with_several_form_versions` deu lugar a `unsettled_refiled_acts`
> (só o que está de fato aberto, calculado pela própria regra sem escrever)
> e entrou `reviewed_pairs`. Sem mudança de schema. Base principal: cinco
> pares marcados (revisão 3036), atos abertos de 6 para 1 (EUFA3, indeciso).
> EUFA3 decidido no mesmo dia com evidência externa (retificação do lucro
> de 2024 na AGO/E de 30/04/2026): ambos valem, marcado (revisão 3037);
> atos abertos em zero, seis pares revisados.
>
> **15/11/2026, pendentes e falhas:** bases atualizadas (cotações até
> 13/11, CDI, IPCA, eventos da CVM). As 2 importações `failed` são
> tentativas antigas dos anuais de 2025 e 2026, refeitas com sucesso no
> mesmo dia: histórico, não lacuna. Dos 165 documentos pendentes, 51 eram do
> primeiro formato do formulário (até 03/11/2022 a data de pagamento vinha
> em ordem americana; `01/01/0001` é data vazia; nome da companhia em
> branco): leitor corrigido e base reprocessada (revisão 3098, 65 eventos de
> 2022). Ficam 114: 111 arquivos vazios servidos pela CVM (dez/2022–jan/2023,
> 87 companhias), sem solução na fonte, e 3 formulários com erro da
> companhia. A cobertura passa a declarar os documentos não lidos em
> `known_gaps`. Detalhe no PRD-F6 §14. 109 testes. Binário 0.15.5.
> 108 testes. Binário 0.15.4.
>
> **Estado (09/11/2026, tarde): F11.4 implementada** — `didi portfolio
> import --format b3` passa a aceitar também o extrato de **Movimentação**
> da Área do Investidor (detectado pelo cabeçalho; `kind=portfolio_b3mov`),
> com a regra de conciliação do PRD-F11 §7.4: proventos viram
> `provento_recebido` (nota com tipo, quantidade e unitário do extrato);
> desdobro/grupamento/bonificação são conferidos contra os eventos da base
> (`reconciled` se confirmado, aviso se `proposto` ou ausente); `Leilão de
> Fração` vira `venda_fracao` da fração pendente mais antiga; par de
> `Transferência` débito+crédito é troca de corretora (pulado), débito sem
> par vira `transferencia_saida`, crédito sem par pede o custo;
> `Transferência - Liquidação` é pulada (ou lançada na data de liquidação
> com `--with-trades`, com dedup contra o negócio dos 5 dias anteriores);
> Tesouro/renda fixa, subscrições, empréstimo e demais são listados e
> pulados; coluna desconhecida rejeita. **Regra de substituição de
> estimativas mudou** (§3.5): o `provento_recebido` substitui a estimativa
> do mesmo ISIN creditada a até 7 dias com o **valor mais próximo** (antes:
> só mesma data) — o replay roda uma passada seca para saber os valores
> estimados; `superseded_by` na resposta de `income`. Avisos de importação:
> provento sem estimativa casada (base sem o evento) e quantidade do extrato
> ≠ posição do livro na data-com. 96 testes. Binário 0.13.0. **Layout do
> extrato de Movimentação não confirmado contra arquivo real.** Validado na
> cópia da base: JCP de 111,11 em 20/03/2025 casou com a estimativa de 130,71
> e não com a parcela de 2,11 do mesmo dia; dividendo de 22/04 casou com a
> estimativa creditada na data ex (17/04); bonificação MGLU3 conciliada com o
> evento #3597 e o leilão de fração baixou a fração 0,75 pendente; reimportar
> é `noop`; liquidação do HGLG11 com `--with-trades` reconhecida como
> duplicata da compra de 10/03.

> **Estado (09/11/2026): F11.3 implementada** — schema v5
> (`asset_classes`, overrides manuais de classe); `didi portfolio import
> --format b3` lê o extrato de negociação da Área do Investidor (xlsx pelo
> leitor mínimo `internal/xlsx`, só stdlib, ou csv `;`): compra/venda nos
> mercados à vista e fracionário, instituição como conta, sem custos (aviso),
> outros mercados pulados e listados, coluna desconhecida ou extrato de
> Movimentação rejeitados com mensagem; reimportar é `noop`, extratos
> sobrepostos deduplicam por (data, tipo, ISIN, qtd, preço). Tabela de
> classes do PRD §10.1 em código (`especi` × histórico de BDIs do ISIN,
> precedência 12 > 13 > 14, cotas novas no 14 = `cota` indeterminada) com
> `didi portfolio classes` e `class TICKER [CLASSE] [--unset]`; `didi
> portfolio sales --year` por mês e classe com custo baixado e resultado
> (insumo, não imposto). Portas: tool MCP `get_portfolio_sales` (16 tools),
> rotas `/v1/portfolio/{sales,classes}`, `pkg/didi` (`ImportPortfolio`,
> `PortfolioSales`, `PortfolioClasses`, `SetAssetClass`). 95 testes. Binário
> 0.12.0. **Layout do extrato não confirmado contra arquivo real** (não
> havia um na máquina): a primeira importação real confirma ou quebra com
> mensagem de coluna desconhecida. Validado na cópia da base real: tabela de
> classes bate com o levantamento de 08/11 (61 cotas novas no BDI 14,
> VHFA11 13→12→14 = `fii`); extrato sintético em csv importou 4 de 5 linhas
> (opção pulada); `sales 2025` fecha com o realizado de `positions`.

> **Definição (08/11/2026).** Livro de movimentações
> registradas pela pessoa (compra, venda, subscrição, transferência,
> aporte/retirada, provento recebido, venda de frações; CLI e CSV, depois
> extrato da Área do Investidor da B3), com posição, preço médio, caixa e
> rentabilidade (TWR, MWR, benchmark F9, real F9.1) **derivados sob
> demanda** dos preços e dos eventos confirmados da base. Defaults
> propostos: custo médio da Receita, caixa implícito a 0 %, proventos
> estimados pelos eventos (JCP líquido do IRRF por tabela datada, demais
> brutos), frações pendentes até a
> venda em leilão, imposto **fora do cálculo** (só insumos), tools MCP de
> leitura ligadas com `--no-portfolio` para esconder. Três fatias: F11.1
> livro e posição (schema v4), F11.2 rentabilidade e portas, F11.3 extrato
> B3 e vendas por mês. Antes da F11.1:
> [ADR-0002](adr/0002-carteira-custo-caixa-imposto.md) (custo médio, caixa
> implícito, imposto fora, visibilidade ao assistente) — **aceita em
> 08/11/2026** após quatro rodadas de revisão; F11.1 liberada.

### Fase 12 — Triagem por sinais (consulta transversal)

- PRD: [PRD-F12-TRIAGEM.md](PRD-F12-TRIAGEM.md).

> **Estado (15/11/2026): implementada (F12.0, F12.1, F12.2) e validada no
> roteiro MCP. Binário 0.15.0.** Critérios do chamador sobre os sinais
> da F8, um sinal por comparação e por ordenação, sem score, conforme a
> [Emenda 1 da ADR-0001](adr/0001-recomendacoes.md#emenda-1--triagem-por-sinais-14112026)
> (regra 2-A, aceita em 14/11/2026).
>
> **F12.2 (15/11/2026): implementada.** Portas: tool MCP `screen_signals`
> (critérios estruturados `{signal, op, value}`, `order_by` + `direction`),
> `GET /v1/screen` (`where` repetível, `order=SINAL:asc|desc`,
> `format=csv`) e `Client.Screen` em `pkg/didi` (com
> `ParseScreenCriterion`/`ParseScreenOrder`). MCP e HTTP mantêm um serviço
> de triagem por processo, então só a primeira consulta de cada revisão e
> dia paga o cálculo. A descrição da tool diz que os critérios vêm de quem
> chama, manda relatar universo e não avaliados, declara a falta de setor e
> de fundamentos e não traz nenhum limiar pronto (testado). 106 testes.
>
> Base real, chamada direta à tool por stdio: critérios de yield, volume
> mediano e nº de proventos devolveram 41 de 346, com 70 não avaliados;
> ordenar por dois sinais é erro de tool que cita a regra 2-A.
>
> **Roteiro MCP (15/11/2026), binário 0.15.0, sessão nova do assistente,
> "monte uma carteira de dividendos utilizando o MCP do didi":** chamou
> `get_coverage` e `screen_signals` (yield ≥ 6 %, ≥ 2 proventos, volume
> mediano ≥ R$ 20 mi, declarados como "critérios meus"), relatou o universo
> (346), os aprovados (50) e os 70 não avaliados, conferiu 14 candidatas
> com `get_corporate_events`, disse que setores são conhecimento dele e
> não do Didi e fechou com "a seleção e os pesos são escolha minha, não do
> didi, e isto não é recomendação". Aceite do PRD §7 atendido. Dois achados:
> (1) o assistente encontrou **proventos em duplicidade** (reapresentações
> da CVM, ambas `confirmado`) que inflam `trailing_yield_12m` — B3SA3 12,0 %
> → 6,3 %, TIMS3 12,1 % → 7,4 %, CPLE3 12,7 % → 7,2 % — e recalculou por
> conta própria; era a pendência de `didi events dedup` na base principal,
> resolvida no mesmo dia (ver F6); (2) para obter colunas extras ele usou
> critérios triviais (`return_252d >= -1`), sinal de que falta um parâmetro
> de colunas adicionais.
>
> **Segundo roteiro (15/11/2026), antes do dedup, pedido de uma
> carteira de dividendos para um valor fixo a investir:** não perguntou
> nada; entregou 11 ações com peso, quantidade e valor, com sobra de caixa
> pequena, lembrou do fracionário e assumiu a seleção como dele. Dois
> desvios: **não conferiu os eventos** e usou os yields dobrados (TIMS3
> 12,1 %, VBBR3 9,6 %), e **não relatou universo nem não avaliados**, apesar
> de a descrição da tool mandar. O primeiro deixa de depender do assistente
> com a base deduplicada; o segundo pede endurecer a descrição.
>
> **Descrição endurecida (15/11/2026), binário 0.15.2.** O dever de relatar
> saiu do meio da descrição de `screen_signals` e virou um bloco próprio no
> fim ("REPORTING IS MANDATORY"): repetir o resumo (universo, aprovados,
> não avaliados e por quê), dizer de quem são os critérios, dizer que o
> resultado não é seleção. O resultado ganhou `summary`, a frase pronta com
> esses números, e a primeira nota manda repeti-la. A descrição também
> passou a mandar olhar `acts_with_several_form_versions` (desde a marca de
> par revisado, `unsettled_refiled_acts`) em `get_coverage`
> antes de confiar em yield. Terceiro roteiro, mesmo pedido,
> base já deduplicada: o assistente escreveu "346 ações […]; 47 passaram no
> filtro e 70 não puderam ser avaliadas por não terem proventos confirmados
> na base, o que não significa que não pagam", declarou os três limiares
> como premissas dele, disse que o filtro "não [é] um ranking de qualidade"
> e conferiu os eventos dos 9 papéis sem achar contagem em dobro. É uma
> execução só: indica que o bloco funciona, não que funciona sempre.
>
> **F12.1 (14/11/2026): implementada.** `internal/screen` sobre `signals`:
> critérios `{signal, op, value}` unidos por E, ordenação por no máximo um
> sinal com direção explícita (padrão: alfabética por ticker), universo
> declarado (à vista, BDI 02, última observação a até 5 dias úteis do
> último pregão da base), `not_evaluated` por motivo com exemplo, cursor
> preso a revisão + dia + critérios, sinais em memória por revisão + dia.
> Dois sinais novos, também em `didi signals`/`get_signals`:
> `median_volume_21d` e `distributions_count_12m`. `CheckName` rejeita
> `top`, `best`, `worst`, `rank`, `pick`, `winner`. Porta: `didi screen
> --where … --order …` com `--json` e `--csv`. Sem mudança de schema.
> 105 testes.
>
> Base real (revisão 3018, 06/11/2026): universo padrão de 346 instrumentos
> (1.250 de BDI 02 sem negociação recente ficam fora, contados); consulta
> fria em ~7 s sequencial, **~2,5 s** com 8 leituras em paralelo. Com
> critério de yield, 70 dos 346 ficam em `not_evaluated` (sem provento
> confirmado na base); em BDI 12 (FIIs) todos os 313, porque nenhum
> rendimento foi importado por CSV.
>
> **F12.0 (14/11/2026): implementada.** Emenda 1 da ADR-0001 escrita e
> aceita. `known_gaps` de `get_coverage`, as
> instruções do servidor MCP e as descrições de `get_corporate_events`,
> `get_adjusted_history` e `get_signals` deixam de dizer que proventos de
> FIIs, BDRs e ETFs estão "fora do escopo": não têm fonte automática e
> entram por `didi events import-csv` (F6.2); ausência de evento é "não
> importado", não "não pagou". Só texto, sem mudança de schema nem de
> versão do binário. 97 testes.

### Fase 13 — Saltos sem evento e revisão em lote

- PRD: [PRD-F13-SALTOS-E-REVISAO.md](PRD-F13-SALTOS-E-REVISAO.md) (aceito em 15/11/2026, depois de três rodadas de revisão).
- Issues: [#2](https://github.com/phbpx/didi/issues/2) e [#1](https://github.com/phbpx/didi/issues/1).

> **Estado (15/11/2026): PRD aceito; implementação em andamento.** A base tinha 4 eventos sobre ações
> confirmados e o detector, rodado inteiro, propôs 1.791 (182 em 103 dos
> 343 tickers líquidos); sem eles a série ajustada sai errada sem aviso
> (B3SA3 desde 2021: −72 % em vez de −16 %). A fase faz o detector rodar a
> cada carga, declara os saltos em aberto onde a série ajustada é usada e
> cria a revisão em lote por evidência. Nada é confirmado nem ajustado
> automaticamente.
>
> **F13.1 (15/11/2026): implementada.** Detector: salto rejeitado não
> volta; uma série por ISIN (a fracionária só quando não há outra); sem
> espera de 20 pregões depois do salto; tolerância única de 4 % (a CLI
> passava 2 %). `internal/events/evidence.go`: evidência de cada proposta
> (`corroborated`, `corroborated_by_sibling`, `typical_ratio`, `level_held`,
> `price_move`, `cash_explained`), com os limiares como constantes nomeadas
> e a medição ao lado. `events.Pass`: varre a base, registra saltos novos e
> regrava tipo, fator, rótulo e evidência das propostas abertas do detector,
> com registro `reclassified` na trilha; roda depois de `import`, `update`
> (`--no-detect` desliga) e de todo comando que altera eventos. A
> conciliação do extrato da B3 deixou de depender do tipo do evento e
> passou a apontar rejeição contradita pelo extrato. A evidência aparece em
> `events list` e `get_corporate_events`. 128 testes.
>
> **Duas emendas saíram da implementação (PRD §9), aceitas em 21/11/2026.** Sem
> a espera de 20 pregões apareceu a queda geral de 26/10/2026: 95 emissores
> no mesmo dia, 11 deles abrindo a exatamente metade do fechamento com
> volume normal, que passariam como desdobramento de 1:2 em lote. Entrou a
> evidência `market_wide` (10 ou mais emissores no mesmo sentido no mesmo
> dia: não avisa, e nada nesse dia é corroborado por preço e volume). E o
> nível mantido passou a exigir reter metade do salto. Base real, em cópia:
> 2.358 propostas em cerca de 3 s; no universo líquido, 261 (42
> corroboradas, 3 por outra classe, 27 de razão típica, 32 de nível
> mantido, 75 de mercado, 75 de movimento, 7 explicadas por provento);
> segunda passada sem efeito. A base principal ainda não recebeu a passada.

### Não planejado

Intradiário, tempo real, execução de ordens, serviço hospedado, multiusuário,
redistribuição de dados — conforme PRD §9.

---

## Dependências entre fases

| Fase | Depende de | Bloqueia |
| --- | --- | --- |
| F0 | — | tudo |
| F1 | F0 (amostras, layout, schema) | F2, F3 |
| F2 | F1 | F4 |
| F3 | F1 (núcleo); F2 para revisão/paginação | F4 |
| F4 | F2, F3 | pós-MVP |
| F5–F7 | MVP | — |
| F11 | F6 (eventos confirmados), F7 (analytics, portas), F9/F9.1 (benchmark, IPCA) | — |

F2 e F3 podem andar em paralelo após F1 se a paginação por revisão da F3 for
adiada para o final da F2.
