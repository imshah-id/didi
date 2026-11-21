# Histórico de versões

**Idioma:** Português · [English](CHANGELOG.en.md)

As mudanças de cada versão, da mais recente para a mais antiga. O projeto
segue [versionamento semântico](https://semver.org/lang/pt-BR/); enquanto a
versão for 0.x, uma versão menor pode mudar contratos. O raciocínio por trás
de cada fase está em [`docs/design/ROADMAP.md`](docs/design/ROADMAP.md).

## Não lançado

- Documentação pública completa em português e inglês (`docs/pt`, `docs/en`).
- Licença MIT, guia de contribuição, código de conduta, política de
  segurança e integração contínua.
- Documentos de projeto (PRDs, ADRs, roadmap) movidos para `docs/design/`.
- `didi version` mostra a versão do módulo quando instalado com `go install`.
- Correção: `didi backup` passa a copiar também os arquivos originais em
  subpastas (documentos da CVM, séries do Banco Central, CSVs manuais,
  extratos).
- Detector de eventos sobre ações (fase 13, primeira parte): roda sozinho
  depois de `import`, de `update` (`--no-detect` desliga) e de todo comando
  que altera eventos; cada proposta ganha uma evidência (`corroborated`,
  `typical_ratio`, `level_held`, `price_move`, `market_wide`,
  `cash_explained`...), visível em `events list` e `get_corporate_events`;
  um salto rejeitado não volta; tolerância padrão de 4 % (a CLI usava 2 %);
  não espera mais 20 pregões depois do salto. Nada é aplicado sem
  confirmação.
- Ajuda corrigida: `update --events` só baixa da CVM junto com `--download`;
  `update --rates` atualiza CDI e IPCA; `rates -h` e `events replace -h`
  mostram o uso; o índice `GET /v1` lista todas as rotas da carteira.

## 0.15.x — 2026-11-15

Triagem por sinais e saneamento dos eventos.

- **Triagem** (`didi screen`, tool MCP `screen_signals`, `GET /v1/screen`,
  `Client.Screen`): instrumentos cujos sinais satisfazem critérios de quem
  chama. Um sinal por comparação, unidos por E, ordenação por no máximo um
  sinal, universo declarado e contagem do que não pôde ser avaliado. Sem
  critérios prontos (ADR-0001, regra 2-A).
- Sinais novos: `median_volume_21d` e `distributions_count_12m`.
- `didi events dedup --dry-run`; a duplicata exata passa a exigir documentos
  diferentes, e parcelas iguais de um mesmo documento canceladas por engano
  são restauradas.
- `didi events distinct`: registra que dois eventos são proventos distintos,
  para os pares que a regra de reapresentação não decide.
- A cobertura de eventos declara reapresentações em aberto
  (`unsettled_refiled_acts`), pares revisados e documentos não lidos.
- Leitor do primeiro formato do formulário de proventos da CVM (datas de
  pagamento em ordem americana até 03/11/2022, data vazia, companhia em
  branco).
- A lacuna de proventos de FIIs, BDRs e ETFs passa a apontar para a
  importação manual por CSV em vez de "fora do escopo".

## 0.14.0 — 2026-11-09

- Regra de reapresentação entre protocolos: o mesmo ato reapresentado com
  versão maior do formulário substitui a linha anterior, pelo valor mais
  próximo em até 10 %.

## 0.13.0 — 2026-11-09

- Carteira: importação do extrato de Movimentação da B3, com conciliação
  contra os eventos da base, leilão de frações e substituição de estimativas
  por proventos recebidos.

## 0.12.0 — 2026-11-09

- Carteira: importação do extrato de Negociação da B3 (`--format b3`),
  classes de ativo e vendas por mês e classe.

## 0.11.0 — 2026-11-08

- Carteira: rentabilidade (TWR, MWR, benchmark, retorno real), proventos
  estimados e registrados, e as portas MCP, HTTP e Go.

## 0.10.0 — 2026-11-08

- Carteira: livro de movimentações, posição, preço médio e caixa implícito.

## 0.9.0 — 2026-11-08

- `didi events import-csv`: eventos manuais por CSV, para o que as fontes não
  trazem (rendimentos de FIIs, proventos anteriores a outubro de 2022).

## 0.8.0 — 2026-11-08

- Exportação CSV na CLI (`--csv`, `--locale`) e na API HTTP (`format=csv`).

## 0.7.0 — 2026-11-08

- Retorno real, deflacionado pelo IPCA (`didi real`, `get_real_return`).

## 0.6.0 — 2026-11-08

- Benchmarks: CDI e SELIC do Banco Central e índices de mercado por ETF da
  própria base (`didi compare`, `didi rates`).

## 0.5.0 — 2026-11-08

- Sinais descritivos (`didi signals`, `get_signals`): condições factuais
  datadas, sem vocabulário de conselho.

## 0.4.0 — 2026-11-08

- Indicadores (retorno, CAGR, volatilidade, drawdown, médias móveis), API
  HTTP local e pacote Go `pkg/didi`.

## Antes de 0.4.0 — 2026-11-08

- Eventos corporativos da CVM e série ajustada.
- Atualização incremental, `status` e busca paginada.
- Base de cotações COTAHIST com carga atômica e idempotente, conflitos
  explícitos, proveniência e servidor MCP somente leitura.
