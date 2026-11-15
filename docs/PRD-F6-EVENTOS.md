# Didi — Fase 6: eventos corporativos e séries ajustadas

**Status:** rascunho para revisão  
**Data:** 08/11/2026  
**Entrega desta etapa:** definição do produto, sem implementação.  
**Base:** [PRD.md](PRD.md) (MVP concluído), [ROADMAP.md](ROADMAP.md) (Fase 6)
e [EVENTOS-CORPORATIVOS.md](EVENTOS-CORPORATIVOS.md) (estudo de fontes, com
as decisões da seção 7 já tomadas).

## 1. Problema

A base do Didi guarda preços nominais, como cotados no pregão. Um
desdobramento faz o preço cair pela metade de um dia para o outro sem que o
acionista tenha perdido nada; um dividendo faz o preço cair pelo valor pago.
Qualquer comparação entre datas que atravesse um desses eventos, e qualquer
indicador da Fase 7, dá resultado errado sem um ajuste.

Hoje o assistente recebe só o aviso "preço não ajustado" e a plataforma
futura não tem como saber que PETR4 pagou proventos ou que MGLU3 fez um
grupamento. O estudo de fontes concluiu que não existe fonte gratuita com os
cinco tipos de evento prontos para uso; existe uma fonte oficial e gratuita
para proventos em dinheiro desde outubro de 2022 (CVM) e nenhuma fonte
estruturada confiável para eventos sobre ações.

## 2. Objetivo e solução proposta

Adicionar ao Didi uma base de **eventos corporativos com proveniência
própria** e uma **série ajustada calculada sob demanda**, sem alterar uma
linha da série bruta. Três pilares:

1. **Importador CVM**: índice IPE e Relatórios de Proventos (PDF) do Portal
   de Dados Abertos, com a mesma disciplina de carga do COTAHIST (atômica,
   idempotente, original preservado, revisão).
2. **Detector de eventos sobre ações** a partir das próprias cotações, que
   produz propostas; nada vira evento confirmado sem ação do usuário.
3. **Ajuste explícito**: tool e comando que devolvem a série ajustada
   junto com o fator aplicado em cada data e a lista de eventos usados.

### Decisões já tomadas (estudo, seção 7)

- Fonte primária: CVM dados abertos, conjunto `cia_aberta-doc-ipe`. O site
  da B3 não é consultado por programa (coleta automatizada vedada).
- Proventos em dinheiro de jan/2021 a set/2022 ficam como **lacuna
  declarada**. brapi Pro adiada.
- Tipo do provento: `subtipo` nulo e editável; nunca inferido por chute.
- Parser de PDF em Go puro, validado com ≥ 100 relatórios reais antes de
  congelar; falha de parse vira documento "pendente".
- FIIs, BDRs e subscrições fora da Fase 6.
- PDFs e índices da CVM guardados indefinidamente em `originals/`.

### Defaults recomendados para as decisões em aberto

Valem como decisão salvo veto.

| Tema | Default recomendado | Por quê |
| --- | --- | --- |
| Chave do evento | Por **ISIN**, não por ticker. O evento se aplica às observações cujo `codisi` é igual ao do evento | O COTAHIST já traz `codisi` em cada linha; o ticker muda e o ISIN acompanha a classe (ON/PN) e a distribuição |
| Data ex | **Derivada**: primeiro pregão com observação, de qualquer instrumento, após a data-com; marcada como derivada | A CVM informa só o último dia com direito; o calendário de pregões já está na base |
| Método de ajuste | Fator multiplicativo retroativo (padrão de mercado): dividendo `f = (Pcom − D) / Pcom`; desdobramento/bonificação `f = 1 / (1 + n)`; grupamento `f = 1 / r`. Preços anteriores à data ex são multiplicados pelo produto dos fatores posteriores | É o método da B3, Economatica e Yahoo; preserva retornos percentuais; reversível |
| Preço-base do dividendo | Fechamento (`preult`) da **própria observação** na data-com; sem observação na data-com, o evento **não se aplica** e a série sai como "não ajustável" nesse trecho | Usar um preço de outro dia inventa um fator; melhor recusar |
| Fator de cotação e moeda | Valor do provento é por unidade; converter pelo `fatcot` da observação; `modref` diferente de R$ torna o evento inaplicável | PRD §6: converter lote não é ajustar; moeda diferente não é comparável |
| Quantidade e volume | Em eventos sobre ações, `quatot` é multiplicado por `1/f`; `voltot` não muda | Volume financeiro é invariante; quantidade de unidades não |
| Precisão | Valores de proventos como decimal exato com **onze** casas (escala fixa 10¹¹, inteiro de 64 bits); fatores como racionais `num/den` inteiros. **Revisto em 08/11/2026:** a premissa "as três últimas casas são sempre zero" caiu na prova com 110 relatórios reais (ex.: `0,13188276162`, `0,07793317353`) | Sem ponto flutuante (PRD §6); nunca arredondar a fonte |
| Detector | Salto `preabe(d+1) / preult(d)` fora de ±25 % **e** compatível (**±4 %**) com uma razão típica, comparando tanto a abertura quanto o fechamento do dia seguinte; instrumento com ≥ 20 observações antes e depois. **Revisto em 08/11/2026:** ±2 % perdia o grupamento real 10:1 de MGLU3 (razão 9,72) | Reduz falsos positivos; eventos reais raramente ficam dentro desse intervalo. Bonificações ≤ 20 % ficam abaixo do limiar e dependem de cadastro manual |
| Atualização | `didi update` passa a incluir eventos quando `--events` (opt-in); comando dedicado `didi events update` | Mesmo padrão do download de COTAHIST: rede só quando pedido |

## 3. Usuários e jornadas

**Carga de eventos:** o usuário roda `didi events update`; o Didi baixa os
índices IPE do ano corrente e anterior, identifica Relatórios de Proventos
novos ou reapresentados, baixa os PDFs, extrai os eventos e relata o que
entrou, o que ficou pendente e o que mudou.

**Detecção:** o usuário roda `didi events detect [PETR4]`; o Didi lista
saltos de preço compatíveis com eventos sobre ações, com o fator estimado e
os documentos da CVM da mesma companhia nos ±30 dias. O usuário confirma,
corrige ou rejeita cada proposta.

**Consulta ajustada:** o assistente pede a série de MGLU3 em 2024. A tool
`get_adjusted_history` devolve a série ajustada, o fator por data, os
eventos aplicados e um aviso se algum trecho não pôde ser ajustado. A série
bruta continua em `get_price_history`, intocada.

**Conferência:** o usuário cola um JSON exportado manualmente do site da B3
ou do Yahoo; `didi events check` compara com a base e lista diferenças.

## 4. Histórias de usuário

19. Como usuário, quero importar os proventos publicados na CVM para não
    digitar eventos à mão.
20. Como usuário, quero que uma reapresentação da companhia atualize o
    evento sem apagar a versão anterior.
21. Como usuário, quero saber quais documentos falharam na extração para
    conferir manualmente.
22. Como usuário, quero que o Didi aponte saltos de preço que parecem
    desdobramento ou grupamento, mas quero confirmar antes de usar.
23. Como usuário, quero cadastrar ou corrigir um evento à mão, com
    justificativa, quando a fonte não o tem.
24. Como usuário, quero uma série ajustada com o fator de cada data para
    poder auditar o cálculo.
25. Como usuário, quero que a série ajustada recuse ou avise quando cruzar um
    período sem cobertura de eventos, em vez de fingir que ajustou.
26. Como consumidor MCP, quero os eventos de um ativo com tipo, datas, valor,
    status e fonte.
27. Como usuário, quero ver a cobertura de eventos por fonte e período, como
    já vejo a de cotações.
28. Como usuário, quero que o backup inclua os eventos e os PDFs originais.

## 5. Requisitos funcionais

### RF-10 — Modelo de eventos

Guardar eventos em tabelas próprias, separadas de `observations`. Campos
mínimos: ISIN, tipo (`dividendo`, `jcp`, `rendimento`, `provento_dinheiro`
quando o subtipo é desconhecido, `desdobramento`, `grupamento`,
`bonificacao`), data de aprovação, data-com, data ex (derivada ou
informada), data de pagamento, valor bruto por unidade **ou** fator como
racional, moeda, status (`proposto`, `confirmado`, `rejeitado`,
`cancelado`), origem (fonte, documento, protocolo, versão, linha), data de
importação e revisão.

Identidade natural de um evento de fonte: `(fonte, protocolo, versão,
ISIN, valor, data de pagamento)`. Identidade de um evento manual ou
detectado: gerada, com o instrumento e a data.

### RF-11 — Importação do índice IPE

Baixar `ipe_cia_aberta_AAAA.zip` do ano corrente e do anterior (os únicos
que a CVM atualiza), guardar o original por SHA-256 e registrar a carga em
`imports` com um tipo de origem novo. Reimportar índice idêntico é `noop`.
Filtrar a categoria "Relatório Proventos" e, para RF-14, "Aviso aos
Acionistas", "Reunião da Administração" e "Assembleia" da mesma companhia.

Rede isolada em um pacote próprio (`internal/cvmsource`), opt-in,
sequencial, com pausa e `User-Agent`, nos moldes de `internal/b3source`. Os
termos do portal permitem a coleta e avisam que a taxa pode ser limitada.

### RF-12 — Importação dos Relatórios de Proventos

Para cada `(protocolo, versão)` ainda não importado, baixar o PDF, validar o
magic number `%PDF` (o servidor devolveu HTML em uma de sete tentativas
durante o estudo; repetir até três vezes), guardar em
`originals/cvm/<protocolo>-v<versão>.pdf` e extrair:

companhia, protocolo IPE do documento societário, ato societário, data de
aprovação, último dia de negociação com direitos, protocolo e versão do
relatório, e por linha: ISIN, valor bruto por unidade, período-base,
exercício, atualização, forma e data de pagamento, parcelas.

Verificações antes de aceitar: ISIN com 12 caracteres e prefixo `BR`; valor
> 0; data-com ≥ aprovação; pagamento ≥ data-com. Qualquer falha deixa o
documento como `pendente`, com o motivo, sem evento.

Eventos extraídos entram como `confirmado` (fonte oficial) com `subtipo`
nulo; o tipo só é preenchido quando o assunto do documento societário
vinculado contiver exclusivamente "Dividendo" ou exclusivamente "Juros sobre
Capital Próprio".

### RF-13 — Reapresentação e cancelamento

Uma versão nova do mesmo protocolo substitui os eventos da anterior na
consulta, mas a anterior permanece com status `cancelado` apontando para a
sucessora. Nunca há atualização in loco. A revisão da base incrementa.

Na prática a CVM quase nunca repete o protocolo: a reapresentação chega sob
protocolo novo, com a versão do formulário incrementada. Esse caso segue a
regra de reapresentação entre protocolos do §6 (mesmo ISIN, aprovação e
data-com; pareamento pelo valor mais próximo em até 10 %), com o mesmo
efeito: a anterior fica `cancelado` apontando para a sucessora.

### RF-14 — Detector de eventos sobre ações

Varrer, por instrumento, os pares de observações consecutivas e sinalizar
saltos conforme o default da seção 2. Para cada sinal, criar um evento
`proposto` com tipo inferido pelo sentido do salto, fator estimado como
razão simples (1:2, 1:4, 1:10, 10:1, 100:1, +5 %, +10 %, +20 %, +33 %, +50 %)
ou "livre" quando nenhuma se encaixa, data ex = data da observação seguinte,
data-com = data da observação anterior, e anexar os documentos da CVM da
companhia (por CNPJ, via FCA/cadastro) nos ±30 dias.

O detector nunca confirma. Rodar de novo não duplica propostas abertas.

### RF-15 — Confirmação e edição manual

`didi events confirm <id> [--type] [--factor num/den] [--ex-date] [--reason]`
e `didi events reject <id> --reason`. `didi events add` cria um evento
manual completo com justificativa obrigatória. Toda ação manual é registrada
com data, campos anteriores e posteriores. Eventos de fonte não são editados:
uma correção manual cria um evento `confirmado` de origem `manual` que
substitui o de fonte, mantendo o original como `cancelado`.

### RF-16 — Série ajustada

Calcular, para um instrumento e um intervalo, a série com `preabe`,
`premax`, `premin`, `premed`, `preult`, `preofc`, `preofv` e `quatot`
ajustados, usando só eventos `confirmado` cujo ISIN é o `codisi` da
observação. Devolver por linha o fator acumulado aplicado; devolver no
cabeçalho os eventos usados, o método, a revisão e os **trechos não
ajustáveis** (sem observação na data-com, moeda diferente, lacuna de
cobertura). Com `strict`, qualquer trecho não ajustável é erro.

A série bruta nunca é alterada nem persistida em forma ajustada.

### RF-17 — Cobertura de eventos

Por fonte, informar data inicial e final dos documentos importados, contagem
de eventos por tipo e status, documentos pendentes e lacunas conhecidas (a
de jan/2021–set/2022 é declarada de fábrica). `get_coverage` e `didi
coverage` ganham um bloco de eventos.

### RF-18 — Operações MCP

| Operação | Entradas principais | Resultado |
| --- | --- | --- |
| `get_corporate_events` | Ticker ou ISIN, intervalo, tipos, status, paginação | Eventos com datas, valores, fator, status, origem e revisão |
| `get_adjusted_history` | Ticker, intervalo, `strict`, paginação | Série ajustada com fator por data, eventos usados, trechos não ajustáveis |
| `get_coverage` (estendida) | Como hoje | Bloco de cobertura de eventos |

Descrições das tools carregam: eventos `proposto` não entram no ajuste; a
série ajustada é derivada e muda com a revisão; o subtipo pode ser
desconhecido; retorno total ainda não considera reinvestimento nem imposto.
O MCP continua somente leitura.

### RF-19 — Interface local

`didi events update [--year AAAA]`, `didi events list [TICKER|ISIN]
[--status] [--from --to]`, `didi events pending`, `didi events detect
[TICKER]`, `didi events confirm|reject|add`, `didi events check FILE.json`,
`didi query --adjusted`. Todos com `--json`.

### RF-20 — Retroativo e backup

Importar as tabelas `capital_social_desdobramento` dos FRE 2022 e 2023 como
eventos `proposto` (sem ISIN; vinculados por CNPJ e espécie, com fator
calculado das quantidades antes/depois). `didi backup` inclui as tabelas
novas e `originals/cvm/`.

## 6. Semântica e qualidade dos dados

- Preço bruto e preço ajustado são séries diferentes; a resposta sempre diz
  qual está devolvendo.
- Um evento se aplica por ISIN. Uma observação cujo `codisi` não tem evento
  confirmado é considerada sem evento, não "ajustada com fator 1 por falta
  de informação": a cobertura é que diz se o período está coberto.
- O valor do provento é o **bruto** publicado. Nenhum imposto é aplicado.
- Data ex derivada é marcada como tal; se a CVM ou o usuário informar a data
  ex, ela prevalece.
- Subtipo desconhecido é devolvido como desconhecido.
- **Mesma data-com não é conflito.** Um anúncio traz vários proventos com a
  mesma data-com (dividendo e JCP, parcelas com pagamentos distintos). A
  regra original deste parágrafo ("mesmo ISIN e data-com com valor diferente
  é conflito, o existente vale") **não vale** e foi substituída pelas três
  seguintes em 09/11/2026, depois de medida contra a base real (§8.1).
- **Duplicata.** Mesmo ISIN, data-com e valor bruto vindos de documentos
  diferentes são a mesma linha repetida (a companhia refaz o formulário a
  cada mudança de cronograma): a repetição é contada e não cria evento; o
  primeiro importado vale.
- **Reapresentação entre protocolos.** O formulário de proventos é a
  declaração de um ato societário; quando a companhia o refaz, o IPE atribui
  **outro protocolo** e a própria companhia incrementa a **versão** do
  formulário. Dois eventos confirmados do mesmo ato — mesmo **ISIN, data de
  aprovação e data-com** — vindos de protocolos diferentes com versões
  diferentes são a mesma linha reapresentada quando os valores diferem em
  até **10 %**: a linha da versão maior substitui a da menor, pareando pelo
  **valor mais próximo**, um para um por versão. A anterior fica `cancelado`
  com `superseded_by`; a nova aponta `supersedes_id`; a revisão incrementa.
  A data de pagamento **não** entra na chave: mudar o cronograma é o motivo
  usual da reapresentação. A regra vale na importação (qualquer ordem de
  chegada: uma versão menor que chegue depois já nasce `cancelado`) e em
  `didi events dedup` para bases carregadas antes dela.
- **O que a regra não decide.** Mesma versão sob protocolos diferentes são
  formulários distintos do mesmo dia (dividendo num, JCP noutro): ambos
  valem. Linha da versão menor sem par em até 10 % na versão maior fica
  `confirmado` e é listada por `didi events dedup` para decisão humana
  (`didi events cancel`). Eventos manuais e do detector nunca entram nesse
  pareamento.

## 7. Desenho técnico proposto

| Módulo | Responsabilidade |
| --- | --- |
| `internal/cvmsource` | Rede: índices IPE, PDFs e FRE. Único pacote novo com `net/http` |
| `internal/proventos` | Parser do Relatório de Proventos: texto do PDF → registros; sem rede, sem banco; testes com amostras sintéticas e amostra real opcional (`DIDI_SAMPLE_PROVENTOS`) |
| `internal/events` | Núcleo: modelo, importação, versões, detector, confirmação, cálculo do ajuste |
| `internal/store` | Schema v2: `event_documents`, `events`, `event_changes`; migração de v1 |
| `internal/query` | Cobertura de eventos e série ajustada |
| `internal/mcpserver` | Duas tools novas e extensão de `get_coverage` |
| `internal/cli` | Subcomandos `events` e `--adjusted` |

Biblioteca de PDF: candidata `ledongthuc/pdf` ou fork `dslipak/pdf`,
decidida após prova com 100 relatórios (seção 10). Se nenhuma biblioteca Go
pura atender, a alternativa é `pdftotext` externo, opcional, com o Didi
reportando "parser indisponível" em vez de falhar.

Nada da Fase 6 depende de rede em consulta. Com os eventos carregados, a
série ajustada é calculada localmente.

## 8. Critérios de aceite e validação proposta

| Cenário | Resultado verificável |
| --- | --- |
| Importar índice IPE real | Contagem de "Relatório Proventos" confere com o CSV; reimportar é `noop` |
| Importar 100 relatórios reais | ≥ 95 extraídos sem pendência; os pendentes têm motivo; nenhum valor divergente da leitura visual em amostra de 20 |
| Petrobras, RCA 06/08/2026 | Seis eventos (3 ISIN ON + 3 PN), data-com 21/08/2026, valores 0,67407131, 0,20250435 e 0,47156696 |
| Reapresentação | Versão 2 substitui a 1 na consulta; a 1 fica `cancelado`; revisão incrementa |
| HTML em vez de PDF | Repetição; após três falhas, documento `pendente`, carga segue |
| Detector em MGLU3 | Propõe grupamento 10:1 com data ex 27/05/2024 e bonificação 5 % com data ex 30/12/2025; nenhuma proposta duplicada ao rodar de novo |
| Confirmar proposta | Evento vira `confirmado` com origem `manual`, histórico de alteração gravado |
| Série ajustada MGLU3 2024 | Fechamento anterior a 24/05/2024 multiplicado por 1/10; `quatot` por 10; `voltot` igual; fator por linha presente |
| Dividendo sem observação na data-com | Trecho marcado não ajustável; `strict` retorna erro |
| Instrumento com `fatcot` 1000 | Provento convertido pelo fator; preço ajustado coerente com a unidade da observação |
| Intervalo cruzando jan/2021–set/2022 | Resposta declara lacuna de cobertura de proventos em dinheiro |
| Série bruta após tudo | `get_price_history` devolve exatamente o que devolvia antes da Fase 6 |
| Backup e restauração | Eventos, documentos e PDFs restaurados; `didi events update` continua incremental |
| Cliente MCP | As duas tools novas aparecem; assistente responde "quanto rendeu PETR4 desde 2023" distinguindo bruto, ajustado e lacunas |

## 8.1 Fatos aprendidos na implementação (08/11/2026)

Verificados com o índice IPE 2026 real (39.173 linhas, 564 Relatórios
Proventos) e 110 PDFs; cada um alterou o desenho ou um default acima.

| Fato | Consequência |
| --- | --- |
| `Protocolo_Entrega` vem **vazio** nas linhas de Relatório Proventos; protocolo, versão e sequência estão só na URL de download (`numProtocolo`, `numVersao`, `numSequencia`) | Identidade do documento extraída da URL; a coluna `Versao` confere com `numVersao` em 564/564 |
| O índice lista **só a última versão** de cada protocolo (171 linhas com versão 2 e apenas 1 protocolo repetido) | Uma reapresentação aparece como linha nova com versão maior; a anterior some do índice e é marcada `superseded` aqui |
| O mesmo formulário cobre **debêntures** (ISIN `…DBS…`), BDRs e units | Eventos cujo ISIN não existe nos `codisi` da base são gravados e contados como **órfãos** (13 em 67 na amostra) |
| Os valores têm **11 casas significativas** | Escala fixa 10¹¹ |
| Linhas "Parcelado" vêm **sem data de pagamento**; as parcelas estão numa tabela própria, com **ponto** decimal, às vezes sem data, e **não** chaveada por ISIN. Alguns "A Vista" também vêm sem data | Data de pagamento opcional; parcelas guardadas no detalhe do evento |
| Todo o texto do PDF está dentro de um **Form XObject**; nenhuma biblioteca Go pura descia nele | Extrator próprio (`internal/pdftext`) sobre as primitivas de `ledongthuc/pdf`, com recursão em XObjects |
| Em nov/2026 a CVM trocou o gerador (iTextSharp → **PDFsharp 6.2.4**, PDF 1.7); os streams terminam sem o checksum zlib, o que o leitor Go trata como erro após entregar todos os bytes; há **padding de NUL** após `%%EOF` em ambos os geradores | Recuperação por stream com aviso; validação estrutural do formulário ("Parcelamento" presente) protege contra truncamento silencioso |
| Um documento da categoria era um **anexo livre da companhia** (Panatlantica, "Anexo 5.3.1 do Manual do Emissor"), não o formulário | Fica `pendente` com motivo — exatamente o comportamento desejado |
| O endpoint `rad.cvm.gov.br` devolve a **página HTML** em vez do PDF muito mais vezes em conexões reutilizadas e com `gzip` (2/6 contra 5/6 sem keep-alive e sem compressão) | Cliente com uma conexão por requisição, `Accept-Encoding: identity`, 4 tentativas; de 6/30 para 40/40 PDFs obtidos |
| Detector: MGLU3 10:1 em 27/05/2024 tem razão abertura/fechamento 9,72 (−2,8 %) | Tolerância ±4 % e comparação também com o fechamento seguinte; achou MGLU3 10:1, WEGE3 1:2 (28/04/2021) e BBAS3 1:2 (16/04/2024) sem falso positivo em PETR4, VALE3, ITSA4 |
| Formulários até o início de 2023 imprimem datas em cultura .NET americana com hora (`2/15/2023 12:00:00 AM`, três palavras) em todos os campos de data | Parser aceita `M/D/YYYY h:mm:ss AM/PM` (ordem americana só quando há hora); 190 documentos de 2022–2023 saíram de pendente |
| 110 documentos de 2022–2023 são **stubs de 2.048 bytes** (só a página "Índice"), servidos assim de forma consistente pela CVM | Pendentes com nota explícita; não há o que extrair |
| Valores ≥ R$ 1.000 vêm sem separador de milhar (`1412,87700000000`; debêntures e ações de alto valor unitário) | Regex de valor aceita inteiros sem pontos |
| Companhias **refazem o formulário** a cada mudança de cronograma, repetindo os mesmos proventos sob protocolos novos (431 de 2.346 eventos na carga 2025–2026); e corrigem valores na 11ª casa em reapresentações (42 pares) | Importação pula `(ISIN, data-com, valor)` já confirmado; `didi events dedup` saneia e lista quase-duplicatas. A regra de "conflito por mesmo ISIN e data-com" do §6 **não vale**: um anúncio traz vários proventos distintos com a mesma data-com |
| **(09/11/2026)** Medido na base completa (4.250 eventos confirmados): entre pares do mesmo ISIN, aprovação e data-com vindos de protocolos diferentes, 272 diferem em até 1 %, 27 entre 1 e 5 %, 5 entre 5 e 10 %, e em 97 % deles a versão maior foi entregue depois. Nem o protocolo do formulário nem o documento societário vinculado se repetem na reapresentação (a companhia publica outro aviso), e a data de pagamento muda em parte delas (placeholders como 31/12 trocados pela data real). Formulários distintos do mesmo dia têm a **mesma versão** (WEG, Telefônica, Kepler Weber) | Chave da reapresentação entre protocolos = `(ISIN, aprovação, data-com)` + versão maior; pareamento pelo valor mais próximo em até 10 %; data de pagamento fora da chave; mesma versão nunca substitui (§6). Os pares acima de 10 % (ex.: ALLD 48,12 → 14,40 no mesmo dia) ficam para decisão humana |
| Vários proventos com a mesma data ex | Um único fator `(Pcom − ΣD)/Pcom` por data ex, convenção de mercado, em vez de fatores multiplicados |

Prova do parser: **107/108 relatórios** extraídos sem pendência (99 %; meta ≥ 95 %).

## 9. Fora do escopo da Fase 6

- Rendimentos de FIIs e eventos de BDRs e ETFs (estudo próprio antes).
- Direitos de subscrição: registrados se vierem na fonte, mas não entram no
  ajuste.
- Valor líquido de imposto, reinvestimento de proventos, retorno total.
- Extração de eventos de atas e avisos em texto livre.
- Qualquer consulta programática ao site da B3, brapi, Yahoo ou agregadores.
- Reconciliação de troca de ticker (item separado do roadmap).

## 10. Decisões pendentes

| Tema | Definição necessária | Estado (08/11/2026) |
| --- | --- | --- |
| Biblioteca de PDF | Prova com 100 relatórios reais: taxa de extração, tempo, tamanho do binário. Decide entre Go puro e `pdftotext` opcional | **Resolvido:** Go puro (`ledongthuc/pdf` + extrator próprio para XObjects); 107/108; ~1 ms por PDF; sem `pdftotext` |
| Limiares do detector | Validar ±25 % e ±2 % contra os eventos conhecidos de 2021–2026 de uma dúzia de ativos; medir falsos positivos | **Parcial:** ±25 %/±4 % validados em 6 ativos de referência (3 eventos reais achados, 0 falsos); bonificações pequenas ficam fora do alcance |
| Eventos com múltiplos ISIN por companhia (recibos, classes) | Confirmar que o `codisi` das observações bate com os ISIN dos relatórios na base atual antes de congelar a chave | **Resolvido:** 54 de 67 ISIN da amostra existem nos `codisi`; os demais são debêntures/BDRs/units sem cotação e ficam como órfãos contados |
| Tipo "RENDIMENTO" em companhias | Entender quando aparece (units, recibos) e se entra no ajuste como dividendo | Em aberto; o ajuste trata qualquer provento em dinheiro pelo bruto, então não bloqueia |
| FRE 2022/2023 como propostas (RF-20) | Mapear CNPJ/espécie → ISIN sem fonte estruturada (o FRE não traz ISIN e os `instruments` não trazem CNPJ) | **Adiado:** exige o FCA (`valor_mobiliario`, ticker ↔ CNPJ) como terceiro conjunto; fora desta entrega |

## 11. Definição de "Fase 6 pronta"

1. Índices IPE de 2022 a 2026 e todos os Relatórios de Proventos importados,
   com taxa de pendência registrada.
2. Os FRE 2022 e 2023 importados como propostas.
3. Detector rodado na base inteira; propostas dos ativos de referência
   (PETR4, VALE3, ITSA4, MGLU3, WEGE3, BBAS3) revisadas e confirmadas.
4. As três tools MCP funcionando no cliente, com descrições semânticas.
5. Todos os cenários da seção 8 com teste automatizado passando.
6. Série bruta byte a byte igual à anterior.
7. Estudo e roadmap atualizados com o que foi aprendido.

## 12. Riscos conhecidos

| Risco | Impacto | Mitigação |
| --- | --- | --- |
| Layout do Relatório de Proventos muda | Parser falha em massa | Documentos ficam pendentes, nunca mal lidos; teste de regressão com amostras reais por ano |
| Portal da CVM limita taxa ou fica fora | Atualização atrasa | Pausa entre requisições; carga incremental retoma de onde parou |
| Detector gera falsos positivos | Trabalho manual | Limiares conservadores; propostas nunca entram no ajuste |
| Evento real sem salto detectável (bonificação pequena) | Série ajustada com erro pequeno não sinalizado | Cobertura declara "eventos sobre ações: só detectados/confirmados"; conferência manual com export da B3 |
| ISIN do relatório não bate com `codisi` da base | Evento órfão | Relatar órfãos na carga; decisão pendente da seção 10 |
| Subtipo desconhecido em quase tudo | Plataforma não distingue JCP | Aceito na Fase 6; fonte paga única continua como opção adiada |

## 13. Glossário

| Termo | Significado |
| --- | --- |
| **Data-com** | Último dia em que comprar o ativo dá direito ao evento ("último dia de negociação com direitos" na CVM). |
| **Data ex** | Primeiro pregão sem o direito; o fator de ajuste se aplica aos preços anteriores a ela. |
| **Fator de ajuste** | Multiplicador aplicado aos preços anteriores à data ex para torná-los comparáveis aos posteriores. |
| **Desdobramento** | Cada ação vira *n* ações; preço cai proporcionalmente. |
| **Grupamento** | *r* ações viram uma; preço sobe proporcionalmente. |
| **Bonificação** | Ações novas distribuídas gratuitamente, em percentual; efeito igual ao de um desdobramento pequeno. |
| **JCP** | Juros sobre capital próprio: provento em dinheiro com retenção de imposto na fonte; o Didi guarda o bruto. |
| **IPE** | Informações Periódicas e Eventuais: conjunto de documentos das companhias no Portal de Dados Abertos da CVM. |
| **Relatório Proventos** | Categoria do IPE que contém o Formulário de Proventos do Empresas.NET em PDF gerado por sistema. |
| **Protocolo / versão** | Identificação de um documento na CVM; uma reapresentação mantém o protocolo e incrementa a versão. |
| **Evento proposto** | Evento sugerido pelo detector ou importado de fonte sem ISIN; não entra no ajuste até confirmação. |

## 14. Evolução

**09/11/2026 — regra de reapresentação entre protocolos (§6).** A regra de
conflito original foi substituída depois que a carteira (PRD-F11) passou a
estimar proventos a partir dos eventos e os pares quase-duplicados ainda
`confirmado` (PETR4 #3564/#3738, #3903/#3950; MGLU3 #325/#455) contavam
duas vezes. `ImportDocumentFile` aplica a regra a cada documento e
`didi events dedup` à base inteira; o resultado da importação ganhou
`events_refiled`, e o de `dedup` ganhou `refilings_cancelled` e passou a
listar em `near_duplicates` só o que a regra não decide.

**15/11/2026 — a regra não tinha sido aplicada à base principal.** A
pendência registrada no roadmap em 09/11 ("a base principal ainda precisa de
`didi events dedup` uma vez") ficou aberta, e a triagem por sinais
(PRD-F12) a expôs: `trailing_yield_12m` somava as duas versões do mesmo
provento (B3SA3 12,0 % em vez de 6,3 %; TIMS3 12,1 % em vez de 7,4 %; CPLE3
12,7 % em vez de 7,2 %). Um assistente percebeu numa execução e não
percebeu na seguinte. A regra em si estava certa; o defeito era a base
poder ficar nesse estado sem que nada o dissesse. Duas mudanças:

- **RF-17, cobertura.** `get_coverage` e `didi events coverage` ganham
  `acts_with_several_form_versions`: atos (ISIN, aprovação, data-com) com
  linhas confirmadas da CVM vindas de mais de uma versão do formulário.
  Quando é maior que zero, entra uma lacuna em `known_gaps` dizendo que o
  mesmo provento pode estar contado duas vezes e que yields podem estar
  superestimados. É leitura pura. O número não zera depois do `dedup`: o
  que sobra são os atos que a regra não decide.
- **`didi events dedup --dry-run`.** Mesmas regras, mesma saída, dentro de
  uma transação descartada: mostra o que seria cancelado e o que ficaria
  para revisão sem mudar a base nem a revisão.

Aplicado à base principal em 15/11/2026 (revisão 3018 → 3019): 279 eventos
cancelados, segunda execução sem efeito, atos com mais de uma versão de 252
para 21. Os 18 pares que a regra não decide (diferenças de 10,8 % a 82 %)
continuam `confirmado`. Olhados um a um, não dão base para uma regra nova:
em vários a "versão maior" foi entregue minutos depois sob outro protocolo
com valor muito diferente (CSUD3 1,209 e 0,629 no mesmo dia; ALLD3 0,481 e
0,144), o que é compatível tanto com correção quanto com dois proventos do
mesmo ato (dividendo num formulário, JCP noutro). Decidir exige ler o
documento; seguem para `didi events cancel`.

**15/11/2026 — linhas do mesmo documento não são duplicatas.** A revisão
dos pares acima achou um defeito no sentido contrário. A passada de
duplicata exata de `didi events dedup` agrupava por (ISIN, data-com, valor)
sem exigir documentos diferentes, e numa execução de 08/11 cancelou **10
linhas legítimas**: parcelas de mesmo valor com datas de pagamento
diferentes (PETR3/PETR4, duas parcelas em cada um de dois atos; WEGE3, três
parcelas; GRND3; SHUL3/SHUL4) e duas linhas de períodos-base diferentes com
o mesmo valor (FIQE3). O yield desses papéis ficava **subestimado** (PETR4
6,5 % em vez de 8,0 %). A importação nunca teve o defeito: ela só compara
com outro documento. Correção:

- a duplicata exata passa a exigir **outro documento**: ficam todas as
  linhas do documento do evento mais antigo do grupo; saem as dos demais;
- `dedup` ganha um passo de **restauração** (`restored`): evento cancelado
  como "duplicate of" outra linha, ainda confirmada, do seu próprio
  documento volta a `confirmado`, com registro `restored` na trilha.
  Cancelamento manual não é desfeito.

Aplicado à base principal em 15/11/2026 (revisão 3019 → 3020): 10
restaurados, segunda execução sem efeito.

**15/11/2026 — revisão dos pares que a regra não decide.** Lidos os
formulários (PDF em `originals/cvm/`) e os campos extraídos. O campo que
decide a maioria é o **"Protocolo Provento"** do formulário (`form_protocol`
no detalhe), que não é o protocolo de entrega do IPE: quando duas linhas têm
o **mesmo** protocolo de provento e versões diferentes, é o mesmo formulário
editado; quando têm protocolos de provento **diferentes** e período-base
diferente, são proventos distintos do mesmo ato.

| Papel (data-com) | Eventos | Evidência | Veredito |
| --- | --- | --- | --- |
| AURA33 (06/03/2025) | #127 0,0833 × #213 0,4718 | #127 e #152 (já substituído por #213) têm o mesmo protocolo de provento 1340295, v1 → v3; o valor passou de US$ para R$ | cancelar #127 |
| B3SA3 (23/09/2025) | #878 0,0665 × #910 0,0783 | #878 (v2) e #879 (v3, idêntico ao #910) têm o mesmo protocolo de provento 1425992, enviados no mesmo dia; 0,0665 é 0,0783 líquido de 15 % | cancelar #878 |
| CAML3 (27 e 28/05/2024) | #3890 e #3891 (com 28/05) × #3937 e #3936 (com 27/05) | os dois proventos (0,0557 e 0,0176) existem; o que se repetiu foi a **data-com**, corrigida de 28 para 27: #3891 e #3936 têm o mesmo protocolo de provento 1235916 (v2 → v3); #3890 e #3937 têm valor, período e pagamento idênticos | cancelar #3890 e #3891; os pares de mesma data-com valem |
| COCE5 (30/04/2024) | #3830 0,9646 × #4388 1,6471 | mesmos dois documentos em que as linhas de COCE3 e COCE6 já foram pareadas pela regra (v1 → v2, AGO/E → AGE); só a PNB passou de 10 % | cancelar #3830 |
| EXCO (BDR, 03/12/2024) | #3644 0,0252 × #4405 0,1043 | mesmo protocolo de provento 1216767, v1 → v3 | cancelar #3644 |
| MULT3 (20/12/2024) | #4211 0,1990 × #864 0,2353 | mesmo ato e período (3º tri/2024); declarado em 09/2024 para pagar em até um ano, reapresentado em 09/2025 com data e valor por ação finais | cancelar #4211 |
| PINE3, PINE4 (08/01/2024) | #3430, #3431 0,2333 × #3464, #3465 0,2081 | mesmo período e pagamento; v1 (RCA) → v3 → v4 (avisos); a v3 já foi substituída pela v4; diferença de 10,8 %, logo acima do limite | cancelar #3430 e #3431 |
| SHUL3, SHUL4 (26/12/2025) | três parcelas v1 × total "Parcelado" v2 | mesmo protocolo de provento 1461581; a v2 traz o total e, no quadro de parcelamento, as mesmas três parcelas da v1 (soma exata) | manter **as parcelas** (têm data de pagamento) e cancelar os totais #1430 e #1429 |
| ALLD3 (05/10/2026) | #2302 0,4812 × #2304 0,1440 | protocolos de provento diferentes; "Complementar/2025" e "Anual/2026" | ambos valem |
| CSUD3 (19/12/2025) | #1312 1,2092 × #1313 0,6288 | protocolos de provento diferentes; "Anual/2025" e "4º tri/2025" | ambos valem |
| MILS3 (19/08/2024) | #4129 0,0755 × #4128 0,1379 | protocolos de provento diferentes; "3º tri/2024" e "Anual/2024" | ambos valem |
| LIPR3 (28/04/2023) | #2682 1,8204 × #2685 0,5481 | protocolos de provento diferentes, mesmo período e datas; nada indica correção | ambos valem (confiança média) |
| EUFA3 (07/05/2026) | #1873 0,0352 × #1872 0,0865 | mesmo protocolo de provento 1513491 (v1 e v2), mas "Anual/2024" e "Anual/2025", entregues juntos; pode ser edição ou dois proventos da mesma AGO | indeciso nesta rodada; decidido depois (abaixo): ambos valem |

Os cancelamentos da coluna "Veredito" são juízo sobre os documentos, não
regra. **Aceitos e aplicados em 15/11/2026** com `didi events cancel`, cada
um com o motivo na trilha (revisão 3020 → 3031): 11 eventos cancelados.
`dedup --dry-run` passou a listar só os seis pares em que ambos valem ou
que estão indecisos (ALLD3, CAML3 de 27/05, CSUD3, EUFA3, LIPR3, MILS3).
Limitação que fica: não há como marcar um par como "revisado, ambos
valem", então esses seis continuam na lista do `dedup` e em
`acts_with_several_form_versions` (11 atos), e a lacuna da cobertura
continua avisando de possível contagem em dobro. Não proponho
transformar "mesmo protocolo de provento, versão maior vence" em regra
automática: EUFA3 mostra que o campo sozinho não basta.

**15/11/2026 — marca de par revisado (`didi events distinct`).** Fecha a
limitação acima. Uma pessoa resolve um par que a regra não decide de dois
jeitos: cancelando um dos eventos (`cancel`) ou declarando que **ambos
valem**:

```
didi events distinct ID_A ID_B --reason "o que os documentos mostram"
didi events distinct ID_A ID_B --reason "..." --withdraw
```

- **O que faz.** Registra na trilha de auditoria (`event_changes`, ação
  `reviewed_distinct` no evento de menor id, com `distinct_from` apontando
  para o outro) que os dois eventos são proventos distintos. Os eventos não
  mudam; a revisão da base incrementa. `--withdraw` devolve o par às regras
  (`review_withdrawn`). Sem tabela nova: o schema continua v5, e a trilha já
  era lida pela regra de reapresentação para outro fim.
- **Exigências.** Motivo obrigatório; dois eventos diferentes, do mesmo
  ISIN, ambos `confirmado`; não marcar duas vezes.
- **Efeito na regra.** Um par revisado nunca é pareado como reapresentação
  (mesmo dentro dos 10 %) nem volta em `near_duplicates`; `dedup` informa
  `reviewed_pairs`. A marca vale para o par, não para o ato: outra linha
  que apareça no mesmo ato segue as regras.
- **Efeito na cobertura.** `acts_with_several_form_versions` foi
  **substituído** por `unsettled_refiled_acts`: atos com reapresentação
  ainda aberta, isto é, linhas que o `dedup` substituiria ou pares sem
  revisão. O número antigo contava também atos já resolvidos pela própria
  regra (versões efetivas iguais) e nunca chegaria a zero. O novo vem da
  mesma função da regra, rodada sem escrever (`resolveRefilings` com
  `apply=false`), então leitura e escrita não divergem. A cobertura ganha
  também `reviewed_pairs`, e a lacuna em `known_gaps` só aparece enquanto
  houver ato aberto.

Aplicado à base principal em 15/11/2026 (revisão 3031 → 3036): os cinco
pares de veredito "ambos valem" foram marcados (ALLD3, CAML3 de 27/05,
CSUD3, MILS3 e LIPR3, este com a ressalva de confiança média no motivo).
`unsettled_refiled_acts` foi de 6 para 1: resta EUFA3, indeciso de
propósito, e é só por ele que a lacuna continua aparecendo.

**15/11/2026 — EUFA3 decidido: ambos valem.** Os formulários não bastavam
(mesmo protocolo de provento 1513491, v1 "Anual/2024" 0,0352 e v2
"Anual/2025" 0,0865, entregues juntos), então a decisão veio de fora da
base:

- notícia de 22/07/2026 sobre comunicado da companhia: depois da assembleia
  de 30/04/2026 "houve uma retificação na destinação do lucro líquido do
  exercício encerrado em 2024, ajustando o valor destinado à distribuição de
  dividendos", a pagar até 31/12/2026 — a mesma AGO/E que aprovou o
  dividendo de 2025;
- o histórico da própria base: a AGO de 28/04/2025 já tinha declarado um
  provento de 2024 (#487, 0,0296), e um complemento de 2024 em 2026 é
  coerente com isso;
- uma busca indicou que o calendário de proventos da B3 lista as duas
  linhas (0,0865 de 2025 e 0,0352 de 2024, ambas com pagamento em
  31/12/2026); **não li a página da B3 nem a ata diretamente**.

Marcado com `didi events distinct 1873 1872` (revisão 3037).
`unsettled_refiled_acts` chegou a **zero**, com seis pares revisados, e a
lacuna de contagem em dobro saiu de `known_gaps`.

O caso confirma a recusa de transformar "mesmo protocolo de provento,
versão maior vence" em regra: aqui a companhia usou um formulário com duas
versões para dois proventos. O que não fechou: os totais em reais citados
na notícia não batem com valor por ação × número de ações para estas duas
linhas, o que não muda a conclusão (a notícia trata de um pagamento de
julho e de saldos remanescentes), mas fica registrado.

Fonte: <https://tmc.com.br/economia/eurofarma-pagara-r-929-milhoes-em-dividendos-aos-acionistas/>.

**15/11/2026 — documentos pendentes e importações falhadas.** Investigação
dos 165 documentos `pending` e das 2 importações `failed` que o `didi
status` mostra.

*Importações falhadas.* São as duas primeiras tentativas dos anuais
`COTAHIST_A2025.ZIP` e `COTAHIST_A2026.ZIP` em 08/11/2026 (trailer com 2
registros a menos; uma linha de 246 bytes). Os mesmos arquivos foram
importados com sucesso minutos depois (importações #7 e #8), e 2025 e 2026
têm cobertura completa (250 e 217 pregões). É histórico, não lacuna; nada a
fazer.

*Documentos pendentes.* 162 dos 165 são de outubro de 2022 a fevereiro de
2023, os primeiros meses do formulário estruturado. Três causas:

| Causa | Docs | O que é | Desfecho |
| --- | --- | --- | --- |
| Data de pagamento em ordem americana | 28 | Os formulários **enviados até 03/11/2022** imprimem a célula como MM/DD/AAAA, sem hora; a partir de 04/11/2022 é dd/mm/aaaa, embora o cabeçalho siga com carimbo americano até o início de 2023. Em 04/11 há os dois | leitor corrigido |
| Data vazia do .NET | 23 | `01/01/0001` na data de pagamento (ou numa parcela): a companhia ainda não tinha fixado a data | lida como "sem data" |
| Denominação social em branco | várias, combinadas com as acima | o formulário não trazia o nome da companhia | nome vem do índice IPE (`company_from_index` no documento) |
| Arquivo vazio da CVM | 111 | PDF de 2 KB só com a página de índice, entregues entre 15/12/2022 e 11/01/2023, de 87 companhias | **sem solução na fonte** |
| Outros | 3 | JBS (1271778): valor bruto de R$ 4,4 bilhões por ação, erro da companhia. Panatlântica (1559266, 1559267): PDF livre da companhia ("Anexo 5.3.1"), não o formulário | seguem pendentes; entrada manual se interessar |

A regra da data foi medida nos 193 formulários antigos da base: último
envio com data inequivocamente americana em 03/11/2022, primeiro com
dd/mm em 04/11/2022. No dia da virada o leitor fica com a leitura que é
data válida e não é anterior à data-com; se as duas servem, não adivinha e
o documento continua pendente. **Nenhum documento já importado tinha data
trocada:** todos os antigos importados foram enviados de 04/11 em diante
(o único de envio anterior foi reentregue em dezembro já em dd/mm).

Reprocessado na base principal com `didi events update --retry-pending
--no-fetch` (revisão 3062 → 3098): **51 documentos importados, 65 eventos
criados** (com data-com de dez/2021 a dez/2022), 38 linhas que já existiam
por protocolo posterior, 5 substituídas por reapresentação, 21 de ISIN sem
cotação (debêntures e CRIs). Nenhum par novo para revisão. Pendentes: 165 →
114.

*O que fica.* Os 111 arquivos vazios são a lacuna real: proventos de fim de
2022 de 87 companhias (Bradesco, B3, Hypera, Localiza, Vivo, entre outras),
dos quais só 24 têm outro documento importado com a mesma data de
referência. Fica fora da janela de yield de 12 meses, mas subestima o
retorno ajustado de quem atravessa dezembro de 2022. A CVM continua
servindo o arquivo vazio (testado em 15/11/2026 para um deles). Saídas:
entrada manual por CSV (`events import-csv`) ou outra fonte. A cobertura
passa a declarar a lacuna em `known_gaps`, com a contagem de documentos não
lidos por ano de entrega.

Fase 7 (indicadores e integração) consome `get_adjusted_history` e a
interface Go do núcleo de eventos. A reconciliação de troca de ticker, ainda
na Fase 6 do roadmap, fica como PRD próprio: usa o mesmo mecanismo de
proposta e confirmação, mas é outro problema.
