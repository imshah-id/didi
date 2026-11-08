# Eventos corporativos — de onde o Didi deve obtê-los

Estudo de fontes para a Fase 6 do [ROADMAP](ROADMAP.md): proventos em
dinheiro (dividendos, JCP, rendimentos), desdobramentos, grupamentos e
bonificações. Iniciado em sessão do Codex em 08/11/2026 (levantamento de
brapi, HG Brasil, UP2DATA e CVM) e concluído neste documento com validação
empírica das fontes em 08/11/2026. Nenhum código foi escrito.

## 1. Resumo e recomendação

**Fonte primária recomendada: Portal de Dados Abertos da CVM**, conjunto
`cia_aberta-doc-ipe` (documentos periódicos e eventuais). Ele é gratuito,
oficial, permite coleta automatizada e contém:

- **Proventos em dinheiro** na categoria **"Relatório Proventos"**: é o
  *Formulário de Proventos* do Empresas.NET renderizado em PDF, com layout
  fixo gerado por sistema. Traz ISIN, valor **bruto** por unidade, data de
  aprovação, **último dia de negociação com direitos (data-com)**, data de
  pagamento, período-base, exercício, forma de pagamento, parcelamento,
  número de protocolo e **versão** (reapresentações). Disponível a partir de
  **outubro/2022**.
- **Desdobramentos, grupamentos e bonificações**: só em documentos textuais
  ("Aviso aos Acionistas" com assunto *Grupamento de Ações* ou
  *Bonificação/Desdobramento*, atas de RCA/AGE). Até o FRE de 2023 havia uma
  tabela estruturada (`capital_social_desdobramento`), descontinuada no
  novo FRE a partir de 2024.

**O site da B3 não pode ser fonte automatizada.** As páginas de dados da B3
(hub de dados públicos, boletim diário, empresas listadas) declaram que "é
expressamente vedada a coleta automatizada, inclusive por meio de
ferramentas de inteligência artificial, para quaisquer finalidades". Os
termos de uso limitam o conteúdo a uso pessoal e proíbem redistribuição.
O site continua útil como **conferência manual** e os dados de lá são
exatamente os mesmos do Formulário de Proventos da CVM (verificado).

**Nenhuma API gratuita** entrega os cinco tipos com histórico: brapi e HG
Brasil cobram por proventos; UP2DATA (B3) é contratado por pessoa jurídica;
Yahoo Finance é não oficial, sem distinção dividendo/JCP e com lacunas.
A brapi no plano Pro resolveria proventos em dinheiro (histórico desde
1996, tipo identificado, valor na escala nominal), mas não eventos sobre
ações, e tem custo mensal alto para o que acrescenta (seção 4.7).

**Decisão (08/11/2026): Fase 6 só com CVM.** O período de jan/2021 a
set/2022 fica sem proventos em dinheiro estruturados, declarado na
cobertura. Um mês único de brapi Pro para preenchimento retroativo fica
como decisão adiada, condicionada às verificações da seção 7.

Consequência para o desenho: a Fase 6 precisa de um **importador de PDFs
estruturados** (Relatório Proventos) e de um **detector de eventos sobre
ações** a partir das próprias cotações, com confirmação assistida por
documentos da CVM. Detalhes na seção 6.

## 2. O que o Didi precisa de um evento

Para calcular uma série ajustada sem destruir a série bruta (ROADMAP F6),
cada evento precisa de:

| Campo | Por quê |
| --- | --- |
| Tipo (dividendo, JCP, rendimento, desdobramento, grupamento, bonificação, subscrição) | Ajuste e tributação diferem |
| Instrumento por **ISIN** (não só ticker) | O ticker muda; o COTAHIST traz `codisi` por linha |
| **Data-com** (último dia com direito) → data ex = próximo pregão | É a data em que o fator de ajuste se aplica |
| Valor **bruto** por unidade (dinheiro) ou **fator/proporção** (ações) | Preços do COTAHIST são brutos; valor líquido de IR não serve |
| Data de aprovação e data de pagamento | Rastreabilidade e caixa |
| Fonte, documento de origem, versão/reapresentação, data de importação | Mesma disciplina de proveniência das cotações (PRD RF-03) |

## 3. Fontes avaliadas

| Fonte | Cobre | Gratuita | Automatizável | Veredito |
| --- | --- | --- | --- | --- |
| **CVM dados abertos — IPE "Relatório Proventos"** | Dividendos, JCP, rendimentos (PDF estruturado) | Sim | Sim (termos permitem; portal pode limitar taxa) | **Primária** para dinheiro, desde out/2022 |
| **CVM dados abertos — IPE avisos/atas** | Grupamento, desdobramento, bonificação (texto livre) | Sim | Índice sim; conteúdo exige extração | **Confirmação** de eventos sobre ações |
| **CVM dados abertos — FRE** | `capital_social_desdobramento` (qtde antes/depois, data aprovação, tipo) e `distribuicao_dividendos` (agregado por exercício) | Sim | Sim | Só até FRE 2023; sem ISIN nem data-com; útil para retroativo 2016–2023 |
| **B3 — site de empresas listadas** (JSON interno `GetListedSupplementCompany`) | Proventos dos últimos ~12 meses; eventos sobre ações e subscrições históricos | Sim | **Não** (vedado nos termos) | Conferência manual |
| **B3 — Hub de dados públicos / Boletim diário** | Cadastro, negócios, índices; sem eventos corporativos listados | Sim | **Não** (vedado) | Não serve |
| **B3 — UP2DATA** | Eventos corporativos completos, com atualizações e cancelamentos | Não (contrato PJ) | Sim | Opção para a plataforma futura |
| **brapi** | Proventos em dinheiro desde 1996 com tipo; `rawRate` (escala nominal) só no Pro; eventos sobre ações iguais aos do site da B3, com as mesmas lacunas | Não (Pro) | Sim | Só para preenchimento retroativo único, se um dia for necessário |
| **HG Brasil** | Proventos e splits; exige plano Professional+ | Não | Sim | Alternativa paga |
| **Yahoo Finance** (`query1.finance.yahoo.com`, não documentado) | Dividendos agregados por data ex, splits | Sim | Sem termos para uso automatizado | Só para **cross-check** |
| **Status Invest, Fundamentus, Investidor10** | Agregadores (scraping) | Sim | Termos não permitem | Não serve |

## 4. Evidências coletadas (08/11/2026)

### 4.1 CVM — IPE "Relatório Proventos"

Índice anual em CSV (`ipe_cia_aberta_AAAA.zip`, ~20 MB/ano, atualizado
semanalmente para o ano corrente e anterior, janela de cinco anos). Colunas:
`CNPJ_Companhia, Nome_Companhia, Codigo_CVM, Data_Referencia, Categoria,
Tipo, Especie, Assunto, Data_Entrega, Tipo_Apresentacao, Protocolo_Entrega,
Versao, Link_Download`.

| Ano | Documentos "Relatório Proventos" | Companhias |
| --- | --- | --- |
| 2021 | 0 | — |
| 2022 | 242 (primeiro em 07/10/2022) | — |
| 2023 | 854 | — |
| 2024 | 903 | — |
| 2025 | 907 | 238 |
| 2026 (até 06/11) | 564 | 189 |

Em 2025, 36 % dos relatórios são reapresentações (versão ≥ 2): o modelo de
eventos precisa aceitar correção/cancelamento, não só inserção.

**Conferência cruzada (Petrobras, RCA de 06/08/2026).** O PDF da CVM
(protocolo 1553780) e o site da B3 trazem os mesmos seis registros: JCP
0,67407131 (pagamento 23/11/2026), JCP 0,20250435 e dividendo 0,47156696
(pagamento 21/12/2026), para ON e PN, data-com 21/08/2026. O Yahoo mostra
uma única linha de 1,348143 em 24/08/2026 (data ex, soma dos três). Ou seja,
o Formulário de Proventos é a origem de todos.

**Lacuna encontrada:** a camada de texto do PDF **não traz o tipo do
provento** (dividendo × JCP); as linhas são distinguíveis só pelo valor. O
tipo vem do documento societário vinculado (Fato Relevante / Aviso aos
Acionistas, indicado no campo "Protocolo IPE") ou de conferência no site da
B3. Para o **ajuste de preço** o tipo é irrelevante (ambos usam o bruto);
para cálculo líquido de IR, não.

**Download:** o `Link_Download` aponta para
`rad.cvm.gov.br/ENET/frmDownloadDocumento.aspx`; devolve o PDF com
`Content-Type: text/html` e `Content-Disposition: attachment`. Em uma de
sete tentativas veio uma página HTML em vez do PDF; a repetição funcionou.
O importador deve validar o magic number `%PDF` e repetir.

### 4.2 CVM — eventos sobre ações

- IPE 2025: 57 "Avisos aos Acionistas" com assunto de grupamento,
  desdobramento ou bonificação; 2026: 68. São PDFs de texto livre, mais atas
  de RCA/AGE com assunto "Distribuição de Dividendos/JCP" (795 em 2025).
- FRE: tabela `fre_cia_aberta_capital_social_desdobramento` existe nos
  FRE 2021–2023 (2021: 275 linhas; 138 desdobramentos, 97 grupamentos, 40
  bonificações; aprovações de 2016 a 2021), com quantidades de ações antes e
  depois por espécie. **Não existe nos FRE 2024 e 2025** (novo modelo da
  Res. CVM 80/22: 36 tabelas contra 56). Não traz ISIN nem data-com.
- `fre_cia_aberta_distribuicao_dividendos` (até 2023) é agregado por
  exercício social, sem data-com: não serve para ajustar preços.

### 4.3 CVM — cadastro e mapeamento

- `cad_cia_aberta.csv`: 2 679 companhias, com `CNPJ_CIA`, `CD_CVM`,
  `DENOM_SOCIAL`, situação. Liga o IPE (por CNPJ/Código CVM) ao emissor.
- FCA `fca_cia_aberta_valor_mobiliario_AAAA.csv`: 995 linhas em 2025, com
  `Codigo_Negociacao` (ex.: PETR4), espécie/classe, mercado, datas de início e
  fim de negociação. Liga emissor ↔ ticker. **Não traz ISIN**; o ISIN vem do
  próprio COTAHIST (`codisi`) e do Relatório Proventos.

### 4.4 B3 — site de empresas listadas (apenas para conferência)

Endpoint interno (`listedCompaniesProxy/CompanyCall/GetListedSupplementCompany`,
não documentado, sujeito a mudança) devolve por emissor:

- `cashDividends`: só a janela recente (PETR: 11/12/2025 → 06/08/2026; BBAS:
  10/11/2025 → 14/08/2026). Campos: ISIN, `label` (DIVIDENDO, JRS CAP
  PROPRIO, RENDIMENTO), `rate`, `approvedOn`, `lastDatePrior` (data-com),
  `paymentDate`, `relatedTo`.
- `stockDividends`: histórico longo (PETR desde 1994, BBAS desde 1996) com
  `factor`: para desdobramento/bonificação é o **percentual de ações novas**
  (100 = dobra; 300 = 1→4; 33,33 = bonificação de 1/3); para grupamento é a
  **razão** (0,1 = 10→1; 0,01 = 100→1). **Incompleto**: faltam os
  desdobramentos de MGLU3 de 2017 e 2019 e o grupamento de 2015, e o
  desdobramento 1→4 de PETR de set/2005, todos presentes no Yahoo.
- `subscriptions`: histórico.
- `GetListedCashDividends` (histórico paginado de proventos) devolveu vazio
  em todas as variantes testadas.

Termos aplicáveis: coleta automatizada vedada; uso exclusivamente pessoal;
redistribuição proibida sem autorização escrita. Mesmo enquadramento já
registrado no PRD §10 para o COTAHIST.

### 4.5 Yahoo Finance

`v8/finance/chart/PETR4.SA?range=max&events=div,splits`: 62 dividendos desde
2005 (agregados por data ex, sem tipo) e 2 splits (2005 4:1, 2008 2:1).
MGLU3: 17 dividendos, 6 splits (inclui 21:20 em 30/12/2025 = bonificação
de 5 %). Valores possivelmente ajustados por splits posteriores. Sem termos
de uso para automação. Vale só como teste de consistência.

### 4.6 brapi (endpoint de demonstração, sem chave, 08/11/2026)

`GET /api/quote/PETR4?dividends=true` devolveu `dividendsData` com:

- `cashDividends`: 178 registros, data-com de 21/03/1996 a 21/08/2026,
  `label` em JCP (73), DIVIDENDO (60) e RENDIMENTO (45); campos `isinCode`,
  `rate`, `approvedOn`, `lastDatePrior`, `exDate`, `paymentDate`, `verified`
  (conferido em documento da empresa) e `rawRate` (nulo fora do Pro). Os
  três proventos de ago/2026 batem com a CVM e com a B3.
- `stockDividends`: os **mesmos três eventos** do site da B3 (1994, 2000,
  2008), com `completeFactor` legível ("2 para 1"). O desdobramento de 2005
  continua ausente: a brapi espelha a B3 e herda as lacunas.
- Planos (FAQ): Gratuito sem dividendos e 3 meses de histórico; Startup 1
  ano, sem `rawRate`; Pro histórico completo, `includeRaw=true`, 20 tickers
  por requisição, 500 mil requisições/mês.

Ressalvas: no exemplo da documentação `exDate` é igual a `lastDatePrior`,
contra a própria definição de data ex; `approvedOn` nulo em parte dos
registros; valores truncados (ITSA4: 0,024242 contra 0,02424250 na B3);
termos sobre retenção local dos dados e preço não localizados na
documentação; `rawRate` e limites do Pro não testados com chave.

O que o Pro acrescentaria sobre a CVM: o tipo do provento e o período
jan/2021–set/2022. O recorrente a CVM já cobre. Custo mensal alto para esse
acréscimo; o único uso que se justifica é um mês avulso para preenchimento
retroativo, e só após as verificações da seção 7.

### 4.7 Base atual do Didi

A base cobre 04/01/2021 → 06/11/2026 (PETR4: 1 458 observações). O
Relatório Proventos começa em out/2022: **para jan/2021–set/2022 não há
fonte estruturada gratuita de proventos em dinheiro**; as opções são as atas
e avisos do IPE (texto), o FRE 2022/2023 (agregado) ou uma fonte paga.

## 5. Lacunas e riscos

1. **Tipo do provento ausente** no texto do Relatório Proventos (4.1).
2. **PDF, não CSV**: exige parser; o layout é gerado por sistema e estável,
   mas é um contrato implícito. Validar com amostra grande (≥ 100 relatórios)
   antes de congelar.
3. **Eventos sobre ações sem fonte estruturada desde 2024**: só documentos
   de texto livre. Ver detector na seção 6.
4. **Janela de cinco anos** no IPE: o histórico só cresce se o Didi guardar
   os arquivos (mesma política dos originais do COTAHIST).
5. **Reapresentações** (36 % em 2025) e cancelamentos exigem versionamento
   por protocolo.
6. **FIIs** (666 séries na base, `RENDIMENTO`) são regulados pelo
   Fundos.NET, não pelo IPE de companhias. O conjunto `fii-doc-inf_mensal`
   (informe mensal estruturado, cinco anos, semanal) é o candidato, **não
   validado** neste estudo.
7. **BDRs e ETFs**: fora deste estudo.
8. **Taxa de requisições**: a CVM avisa que pode limitar; importar com pausa
   e `User-Agent`, como no `internal/b3source`.

## 6. Desenho proposto para a Fase 6

Sem alterar o núcleo de cotações. Mesmos princípios do PRD: nada é inferido
em silêncio, tudo tem proveniência, série bruta intocada.

1. **Modelo** `events`: `(isin, tipo, data_aprovacao, data_com, data_ex,
   data_pagamento, valor_bruto | fator_numerador/denominador, moeda,
   fonte, documento_origem, protocolo, versao, status
   {proposto, confirmado, cancelado}, importado_em)`. Chave natural:
   `(fonte, protocolo, versao)`. A data ex é **derivada** do calendário de
   pregões da própria base (próximo dia com observação após a data-com) e
   marcada como derivada.
2. **Importador CVM-IPE** (`internal/cvmsource`, único pacote novo com rede):
   baixa o índice anual, filtra categoria "Relatório Proventos", baixa os
   PDFs novos (por protocolo/versão), guarda o original em
   `~/.didi/originals/cvm/`, extrai os campos e grava eventos
   `confirmado` quando o parser bate em todas as verificações (ISIN válido,
   valor > 0, data-com ≥ aprovação, pagamento ≥ data-com).
3. **Detector de eventos sobre ações**: varre a série bruta por ISIN e
   sinaliza saltos entre fechamento e abertura seguinte compatíveis com
   razões típicas (1:2, 1:4, 1:10, 10:1, 100:1, +5 %, +10 %, +33 %…), gerando
   eventos `proposto` com o fator estimado e a data. O índice IPE é
   consultado para anexar os avisos/atas da companhia nos ±30 dias. A
   confirmação é **manual** (`didi events confirm <id> --factor …`), como já
   previsto para troca de ticker.
4. **Conferência opcional**: comando `didi events check` que compara os
   eventos da base com um JSON colado pelo usuário (export manual do site
   da B3 ou do Yahoo), sem fazer requisições a esses sites.
5. **MCP**: `get_corporate_events(codneg|isin, from, to)` com status e
   proveniência por evento; `get_adjusted_history` só usa eventos
   `confirmado` e devolve o fator aplicado por data.
6. **Retroativo 2021–2022**: importar o FRE 2022/2023
   (`capital_social_desdobramento`) como eventos `proposto`; proventos em
   dinheiro desse período ficam como lacuna declarada (decisão na seção 7).

## 7. Decisões

Recomendações de 08/11/2026, adotadas como base do PRD da Fase 6 salvo
veto.

| Tema | Decisão | Justificativa |
| --- | --- | --- |
| Tipo do provento | "Provento em dinheiro" com `subtipo` nulo e editável; preencher automaticamente só quando o assunto do documento vinculado for inequívoco; o MCP responde "tipo não identificado" | O ajuste usa o valor bruto e independe do tipo; o assunto mais comum no IPE ("Dividendos/Juros sobre Capital Próprio") é ambíguo |
| Parser de PDF | Biblioteca Go pura, só extração de texto (`ledongthuc/pdf` ou o fork `dslipak/pdf`), não testadas ainda; validar com ≥ 100 relatórios reais; falha de parse vira evento "pendente" com original guardado; testes com amostras sintéticas e amostra real opcional por variável de ambiente | Mantém o binário único; o PDF é gerado por sistema, sem necessidade de OCR; `pdfcpu` é grande demais e `unidoc` é comercial |
| Período jan/2021–set/2022 | **Lacuna declarada.** `get_coverage` informa a data inicial de eventos por fonte; `get_adjusted_history` avisa ou recusa quando o intervalo cruza o período sem cobertura | Coerente com não inventar dados; atas em texto livre são caras e incertas |
| brapi Pro (mês único para retroativo) | **Adiada.** Só se séries ajustadas de 2021–2022 virarem necessidade concreta. Pré-requisitos: (a) confirmar nos termos da brapi que os dados podem ser mantidos localmente após o cancelamento; (b) confirmar com chave real que `rawRate` vem preenchido no histórico antigo | Custo mensal alto para acrescentar só tipo e 21 meses; o plano Startup não serve (1 ano, sem `rawRate`) |
| FIIs | Fora da Fase 6; estudo próprio curto antes de uma Fase 6.1, validando se `fii-doc-inf_mensal` traz valor por cota e data-base por distribuição | Regulação pelo Fundos.NET, não pelo IPE de companhias; não verificado |
| Retenção | Guardar PDFs e CSVs de índice indefinidamente em `~/.didi/originals/cvm/`, com SHA-256, incluídos no `didi backup` | O portal só mantém cinco anos; ~250 KB por relatório, na faixa de 225 MB/ano |

## 8. Referências

- CVM, conjunto IPE: <https://dados.cvm.gov.br/dataset/cia_aberta-doc-ipe>
- CVM, conjunto FRE: <https://dados.cvm.gov.br/dataset/cia_aberta-doc-fre>
- CVM, conjunto FCA: <https://dados.cvm.gov.br/dataset/cia_aberta-doc-fca>
- CVM, cadastro: <https://dados.cvm.gov.br/dataset/cia_aberta-cad>
- CVM, termos do portal: <https://dados.cvm.gov.br/about>
- CVM, Formulário de Proventos (Empresas.NET): <https://www.gov.br/cvm/pt-br/assuntos/regulados/consultas-por-participante/companhias/envio-de-informacoes-enet/06-formulario-de-proventos>
- B3, formulário de proventos no site: <https://clientes.b3.com.br/w/disponibilizacao-no-site-b3-do-formulario-de-proventos-em-dinheiro-das-companhias-listadas>
- B3, termos de uso: <https://www.b3.com.br/pt_br/termos-de-uso-e-protecao-de-dados/termos-de-uso/>
- B3, hub de dados públicos: <https://www.b3.com.br/pt_br/dados/hub-de-dados-publicos/>
- B3, UP2DATA: <https://www.b3.com.br/pt_br/market-data-e-indices/servicos-de-dados/up2data/dados-disponiveis/>
- brapi, limites do plano gratuito: <https://brapi.dev/faq/o-plano-gratuito-tem-limitacoes-importantes>
- brapi, endpoint de dividendos: <https://brapi.dev/docs/acoes/dividendos>
- HG Brasil, proventos: <https://hgbrasil.com/docs/finance/dividends/>
