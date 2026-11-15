# Histórico de decisões / Design history

**English:** this folder holds the working documents written while Didi was
being built: requirements, architecture decisions, source studies and the
roadmap. They are in Portuguese and are kept as they were written, as a
record of why things are the way they are. For how to use Didi, read the
guides in [`../en/`](../en/README.md).

Esta pasta guarda os documentos de trabalho escritos enquanto o Didi era
construído. Eles registram **por que** cada coisa é como é, e ficam como
foram escritos: têm tom de diário, citam medições feitas numa base real na
data em que foram escritos e não são atualizados a cada mudança do código.
Para saber **como usar** o Didi, leia os guias em [`../pt/`](../pt/README.md);
quando um guia e um documento daqui divergirem, vale o guia (e o código).

## Decisões de arquitetura (ADRs)

| Documento | Decisão |
| --- | --- |
| [ADR-0001 — Recomendações de investimento](adr/0001-recomendacoes.md) | O Didi não recomenda; expõe fatos e sinais descritivos. A Emenda 1 (regra 2-A) diz em que condições uma triagem por sinais não é um ranking |
| [ADR-0002 — Carteira: custo, caixa e imposto](adr/0002-carteira-custo-caixa-imposto.md) | Preço médio da carteira, caixa implícito, imposto fora do escopo, visibilidade ao assistente |

## Requisitos por fase (PRDs)

| Documento | Assunto |
| --- | --- |
| [PRD](PRD.md) | O produto: base local de cotações, garantias de carga, escopo do MVP |
| [PRD-F6 — Eventos](PRD-F6-EVENTOS.md) | Eventos corporativos, série ajustada, regras de duplicata e reapresentação (§6) e o que foi aprendido depois (§14) |
| [PRD-F7 — Integração](PRD-F7-INTEGRACAO.md) | Indicadores, API HTTP e pacote Go |
| [PRD-F8 — Sinais](PRD-F8-SINAIS.md) | Sinais descritivos e a regra de vocabulário |
| [PRD-F9 — Benchmark](PRD-F9-BENCHMARK.md) | CDI, SELIC, IPCA e índices por ETF |
| [PRD-F11 — Carteira](PRD-F11-CARTEIRA.md) | Livro de movimentações, posição, rentabilidade, extratos da B3 |
| [PRD-F12 — Triagem](PRD-F12-TRIAGEM.md) | Consulta transversal por sinais |
| [PRD-F13 — Saltos e revisão](PRD-F13-SALTOS-E-REVISAO.md) | Aviso de salto de preço sem evento confirmado e revisão em lote das propostas do detector |

## Estudos e planejamento

| Documento | Assunto |
| --- | --- |
| [Eventos corporativos: estudo de fontes](EVENTOS-CORPORATIVOS.md) | O que a CVM e a B3 publicam e o que dá para usar |
| [Rendimentos de FIIs: estudo de fonte](FII-RENDIMENTOS.md) | Por que os FIIs não têm fonte automática |
| [Casos de uso](CASOS-DE-USO.md) | As perguntas que o Didi responde e as que ainda não |
| [Roteiro](ROADMAP.md) | As fases, o que cada uma entregou e o que foi medido |
