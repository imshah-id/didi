# Eventos corporativos e série ajustada

**Idioma:** Português · [English](../en/events.md)

Esta página explica como o Didi guarda proventos, desdobramentos, grupamentos e bonificações, de onde eles vêm, como você os confere e corrige, e como eles viram a série ajustada. É para quem quer comparar preços ao longo do tempo sem ser enganado por um desdobramento ou por um dividendo, e para quem precisa entender por que um yield ou um retorno saiu do jeito que saiu.

## O que são eventos e por que importam

A série de cotações que você importa da B3 é **nominal**: o preço de cada pregão, como foi negociado. Dois tipos de evento fazem esse preço mudar sem que o valor do investimento mude.

| Grupo | Tipos no Didi | O que acontece |
| --- | --- | --- |
| Distribuição em dinheiro | `dividendo`, `jcp`, `rendimento`, `provento_dinheiro` | A companhia paga um valor por ação; no primeiro pregão sem direito (data ex) o preço tende a abrir menor |
| Evento sobre a quantidade de ações | `desdobramento`, `grupamento`, `bonificacao` | A quantidade de ações muda e o preço muda na proporção inversa |

Alguns termos que aparecem na página inteira:

- **Data-com** (`com_date`): último dia em que quem tem o papel tem direito ao provento.
- **Data ex** (`ex_date`): primeiro pregão sem direito. Quando a fonte não informa, o Didi usa o primeiro pregão da base depois da data-com e marca `ex_date_derived`.
- **JCP**: juros sobre capital próprio, um provento em dinheiro com imposto retido na fonte.
- **ISIN**: código internacional do papel (`BRPETRACNPR6`). Os eventos são guardados por ISIN, não por ticker, porque o ticker pode mudar.
- **`provento_dinheiro`**: provento em dinheiro cujo tipo a fonte não deixou claro. O Didi só usa `dividendo`, `jcp` ou `rendimento` quando o texto do documento cita exatamente um deles; em caso de dúvida, fica o tipo genérico.

Os valores são sempre **brutos por unidade**, com onze casas decimais, como no formulário da CVM. Nenhum imposto é aplicado.

## Fontes e seus limites

| O quê | Fonte | Limite |
| --- | --- | --- |
| Proventos em dinheiro de companhias abertas | Portal de Dados Abertos da CVM: índice IPE (catálogo de documentos) e os PDFs "Relatório de Proventos" | O formulário só é estruturado desde **outubro de 2022**. Antes disso, só o que você cadastrar |
| Desdobramento, grupamento, bonificação | Nenhuma fonte estruturada | Vêm do detector de saltos de preço, e só valem depois que você confirma |
| Proventos de FIIs, BDRs e ETFs | Nenhuma fonte automática | Só existem na base se você importar (`didi events import-csv`). Sem eventos, leia "não importado", nunca "não pagou" |

Além disso, alguns PDFs da CVM não podem ser lidos (formulário fora do padrão, arquivo vazio servido pela própria CVM). Eles ficam **pendentes**, com o motivo, e os proventos declarados só neles faltam na base. O comando `didi events coverage` diz quantos são. Mais detalhes em [Fontes de dados](data-sources.md).

## Ciclo de vida de um evento

Cada evento tem um status:

| Status | Significado | Entra na série ajustada e na carteira? |
| --- | --- | --- |
| `proposto` | Sugerido pelo detector de saltos; ainda ninguém conferiu | Não |
| `confirmado` | Veio de um documento da CVM, ou uma pessoa confirmou ou cadastrou | **Sim** |
| `rejeitado` | Proposta descartada por uma pessoa | Não |
| `cancelado` | Substituído por uma reapresentação ou por uma correção manual, ou cancelado por uma pessoa | Não |

E uma origem (`source`): `cvm_ipe` (lido de um PDF da CVM), `detector` (proposta do detector) ou `manual` (cadastrado, importado por CSV ou confirmado por você).

Só eventos `confirmado` entram em qualquer cálculo.

## Fluxo de trabalho

### 1. Buscar os eventos da CVM

```sh
didi events update
```

O comando baixa o índice IPE do ano atual e do anterior, registra os documentos "Relatório de Proventos" listados, baixa os PDFs novos, lê cada um e cria os eventos como `confirmado`. As requisições são sequenciais e com pausa entre elas.

| Flag | Efeito |
| --- | --- |
| `--years 2025,2026` | Anos dos índices (padrão: ano atual e anterior) |
| `--no-fetch` | Não baixa nada; usa só os índices e PDFs que já estão no disco |
| `--limit N` | Processa no máximo N documentos nesta execução (0 = todos) |
| `--retry-pending` | Tenta ler de novo os documentos que ficaram pendentes (útil depois de atualizar o Didi) |

Os índices ficam em `~/.didi/incoming/cvm` e os PDFs em `~/.didi/originals/cvm`.

Saída ilustrativa:

```text
completed ipe_cia_aberta_2026.zip: 61234 rows, 1520 proventos documents, 14 new, 1506 unchanged, 0 superseded
documents: considered 14 · fetched 14 · imported 13 · pending 1 · unavailable 0 · skipped 0
events: created 19 · cancelled (reapresentação) 2 · replaced by a refiling of the same act 1 · repeated lines 4 · orphan ISIN 0 · ex dates filled 3 · base revision 412
see: didi events pending
```

"Orphan ISIN" conta eventos de papéis que não têm cotação na sua base (debêntures, por exemplo). "Ex dates filled" são datas ex que puderam ser derivadas porque a base já tem o pregão seguinte à data-com.

`didi update --events` roda a mesma atualização depois de importar cotações, para os índices do ano atual e do anterior. Atenção: nesse comando o download da CVM só acontece junto com `--download`; sem ele, só é processado o que já está no disco.

### 2. Consultar

```sh
didi events list PETR4
didi events list BRPETRACNPR6 --from 2025-01-01 --type jcp,dividendo
didi events list PETR4 --all
```

O argumento é um ticker ou um ISIN. Sem `--status` nem `--all`, a lista traz `confirmado` e `proposto`.

| Flag | Efeito |
| --- | --- |
| `--from`, `--to` | Intervalo de data-com (`YYYY-MM-DD`) |
| `--type` | Tipos, separados por vírgula |
| `--status` | Status, separados por vírgula |
| `--all` | Inclui `rejeitado` e `cancelado` |
| `--limit` | Máximo de linhas (padrão 200) |
| `--after ID` | Continua depois deste id (a saída avisa com `more: --after N`) |

Saída ilustrativa:

```text
ID    ISIN          TYPE       STATUS      COM         EX           PAYMENT     VALUE          FACTOR  SOURCE   DOC   NOTE
1203  BRXXXXACNPR1  dividendo  confirmado  2025-04-16  2025-04-17*  2025-05-20  0.35000000000          cvm_ipe  877
1388  BRXXXXACNPR1  jcp        confirmado  2025-08-21  2025-08-22*  2025-09-22  0.12000000000          cvm_ipe  912
2 events · revision 412 · ex* = derived from the base calendar
```

Com `--json` você recebe todos os campos, inclusive `supersedes_id`, `superseded_by`, `detail` e `reason`. Com `--csv`, a mesma lista em CSV.

### 3. Ver o que não foi lido

```sh
didi events pending            # documentos pendentes e indisponíveis, com o motivo
didi events docs --status imported --limit 20
```

`docs` lista os documentos de origem. Os status são `listed` (no índice, ainda não processado), `imported`, `pending` (o leitor não entendeu; a coluna NOTE diz por quê), `superseded` (existe versão mais nova do mesmo protocolo) e `unavailable` (a CVM não devolveu um PDF). `pending` é o mesmo que `docs --pending`.

O Didi nunca adivinha um documento que não entendeu. Se o provento importa para você, cadastre-o à mão (`add` ou `import-csv`, abaixo).

### 4. Detectar eventos sobre ações

```sh
didi events detect MGLU3
didi events detect                      # todos os papéis do mercado à vista
```

O detector percorre a série e procura saltos entre o fechamento de um dia e a abertura do seguinte. Quando o salto fica perto de uma proporção típica (1:2, 10:1, +10 %...), a proposta já vem com tipo e fator; se não, vem com rótulo `livre` e sem fator. Mudança de fator de cotação (`fatcot`) não é tratada como evento.

| Flag | Efeito |
| --- | --- |
| `--threshold` | Salto relativo mínimo entre fechamento e abertura seguinte (padrão 0.25) |
| `--tolerance` | Distância relativa máxima até uma proporção típica (padrão 0.04) |
| `--min-obs` | Observações exigidas antes do salto (padrão 20); depois dele, nenhuma |
| `--bdi` | Filtra por código BDI |

Cada salto vira um evento `proposto`. Rodar de novo não duplica propostas, e um salto que você rejeitou não volta: a coluna NEW mostra o que é novo. Uma proposta é uma hipótese; um salto de preço pode ter outras causas, e nada é aplicado à série ajustada nem à carteira antes da sua confirmação.

Você não precisa lembrar de rodar o detector: a mesma passada roda sozinha depois de `didi import`, de `didi update` e de todo comando que altera eventos (`--no-detect` desliga nas cargas). A cada passada, as propostas abertas do detector são reclassificadas e ganham uma **evidência**, que diz o que os preços, o volume e os outros eventos em volta do salto mostram. A evidência descreve os dados; não é nota nem veredito.

| Evidência (`evidence`) | O que os dados mostram |
| --- | --- |
| `corroborated` | Razão inteira (1:n ou n:1), o preço ficou no novo patamar e o volume financeiro continuou parecido, como num desdobramento ou grupamento |
| `corroborated_by_sibling` | Razão inteira e patamar mantido, e outra classe da mesma companhia tem a mesma razão na mesma data, corroborada por conta própria ou já confirmada |
| `typical_ratio` | Razão típica e patamar mantido, sem a corroboração acima (inclui as razões de bonificação e os saltos recentes) |
| `level_held` | Sem razão típica, mas o preço ficou no novo patamar |
| `price_move` | O preço não ficou no novo patamar |
| `market_wide` | Dez ou mais companhias saltaram no mesmo sentido no mesmo dia: é o mercado, não um evento de uma companhia |
| `cash_explained` | Um provento em dinheiro confirmado com a mesma data ex explica a queda |

A evidência aparece em `didi events list` e em `get_corporate_events`, com os números que a decidiram. Ela erra: uma cisão passa pelos mesmos testes de um desdobramento, e uma queda de mercado pode manter o volume. Por isso continua valendo a regra de que só a sua confirmação aplica um evento.

### 5. Confirmar ou rejeitar uma proposta

```sh
didi events confirm 2675 --reason "AGE de 2024-05-24 aprovou grupamento 10:1" --factor 1/10
didi events reject 2680 --reason "queda de preço, não houve evento"
```

`--factor N/D` significa: quantidade nova = quantidade antiga × N / D. Um grupamento de dez ações em uma é `1/10`; um desdobramento de uma em duas é `2/1`; uma bonificação de 10 % é `110/100`.

`confirm` aceita também `--type`, `--ex-date` e `--com-date` para corrigir o que o detector propôs. Um evento sobre ações só pode ser confirmado com fator. O evento confirmado passa a ter origem `manual`, porque foi uma pessoa que respondeu por ele; a evidência do detector fica guardada.

### 6. Cadastrar um evento à mão

```sh
didi events add --isin BRPETRACNPR6 --type dividendo --com 2021-06-28 --value 0.5 --payment 2021-07-15 --reason "aviso aos acionistas de 2021-06-15"
```

| Flag | Efeito |
| --- | --- |
| `--isin` | ISIN do papel (obrigatório) |
| `--type` | `dividendo`, `jcp`, `rendimento`, `provento_dinheiro`, `desdobramento`, `grupamento` ou `bonificacao` |
| `--com` | Data-com (obrigatória) |
| `--value` | Valor bruto por unidade (eventos em dinheiro) |
| `--factor N/D` | Fator (eventos sobre ações) |
| `--ex` | Data ex (padrão: próximo pregão da base depois da data-com) |
| `--approval`, `--payment` | Datas de aprovação e de pagamento |
| `--reason` | Motivo (obrigatório) |

O evento entra como `confirmado`, origem `manual`.

### 7. Corrigir ou cancelar

```sh
didi events replace 1203 --isin BRXXXXACNPR1 --type dividendo --com 2025-04-16 --value 0.36 --reason "valor retificado no aviso de 2025-04-20"
didi events cancel 1388 --reason "provento cancelado pela companhia"
```

`replace ID` usa as mesmas flags de `add`: cancela o evento antigo e registra o corrigido no lugar, com um apontando para o outro. `cancel` retira um evento confirmado sem substituto. Os dois valem só para eventos `confirmado`.

### 8. Importar um CSV

Para o que as fontes não cobrem (rendimentos de FIIs, proventos anteriores a outubro de 2022):

```sh
didi events import-csv rendimentos.csv --reason "informes do administrador, consulta manual"
```

| Coluna | Obrigatória | Conteúdo |
| --- | --- | --- |
| `isin` ou `codneg` | Uma das duas | ISIN, ou o ticker (precisa corresponder a um único ISIN na base) |
| `type` | Sim | Um dos sete tipos |
| `com_date` | Sim | Data-com |
| `ex_date` | Não | Data ex; se faltar, é derivada do calendário da base |
| `payment_date` | Não | Data de pagamento |
| `approval_date` | Não | Data de aprovação |
| `value` | Eventos em dinheiro | Valor bruto por unidade |
| `factor` | Eventos sobre ações | `N/D` |
| `note` | Não | Observação, guardada junto do motivo |

Dialetos aceitos: separador vírgula ou ponto e vírgula (detectado pela primeira linha), decimal com ponto ou vírgula, datas como `2025-03-31`, `20250331` ou `31/03/2025`. Os nomes das colunas não diferenciam maiúsculas; uma coluna desconhecida recusa o arquivo.

```text
codneg;type;com_date;payment_date;value;note
XXXX11;rendimento;31/03/2025;14/04/2025;0,85;informe de março
XXXX11;rendimento;30/04/2025;15/05/2025;0,85;informe de abril
```

O arquivo inteiro é validado antes: uma linha ruim recusa tudo. O mesmo arquivo importado de novo é um `noop`. Uma linha igual a um evento já confirmado (mesmo ISIN, data-com e valor) é contada como duplicada e não cria nada. Os eventos entram como `confirmado`, origem `manual`, e o arquivo é guardado em `~/.didi/originals/manual`.

### 9. Conferir a cobertura

```sh
didi events coverage
```

Saída ilustrativa:

```text
revision 412 · confirmed events 2021-03-10 → 2026-12-15 · open proposals 3 · orphan ISIN 40 · unsettled refiled acts 2 · reviewed pairs 1
SOURCE   TYPE               STATUS      COUNT
cvm_ipe  provento_dinheiro  cancelado   51
cvm_ipe  provento_dinheiro  confirmado  830
manual   grupamento         confirmado  1

DOCUMENTS  STATUS    COUNT
cvm_ipe    imported  640
cvm_ipe    pending   12
gap: Cash distributions (dividends, JCP) are structured at the CVM only since October 2022; ...
gap: 12 CVM document(s) could not be read (...; see `didi events pending`): ...
```

As linhas `gap:` são as lacunas conhecidas da base. Leia-as antes de confiar em um yield ou em um retorno ajustado. O significado de `unsettled refiled acts` e `reviewed pairs` está na seção sobre reapresentações.

## Proveniência e trilha de auditoria

- Cada evento da CVM aponta para o documento de origem (protocolo, versão, linha) e o PDF fica guardado em `~/.didi/originals/cvm`.
- **Eventos de fonte nunca são editados.** Uma correção cria um evento manual e cancela o anterior, com ponteiros entre os dois (`supersedes_id` no novo, `superseded_by` no antigo).
- Toda ação manual exige `--reason`. O motivo e o estado antes e depois vão para a trilha de auditoria (tabela `event_changes`).
- Toda mudança que afeta resultados incrementa a **revisão** da base. As respostas informam a revisão em que foram calculadas.

## Reapresentações e duplicatas

As companhias refazem o formulário de proventos com frequência: mudou a data de pagamento, o valor por ação foi recalculado, havia um erro. Cada reenvio é um documento novo. Sem cuidado, o mesmo provento seria contado duas vezes, e o yield e o retorno ajustado sairiam inflados. O Didi trata isso com três regras, aplicadas na importação.

**Nova versão do mesmo protocolo.** Quando chega uma versão maior de um documento já importado, os eventos da versão anterior ficam `cancelado`, apontando para os novos, e o documento antigo fica `superseded`.

**Duplicata exata entre documentos.** Mesmo ISIN, mesma data-com e mesmo valor bruto em **documentos diferentes** são a mesma linha repetida. A repetição é contada ("repeated lines") e não cria evento; vale o primeiro importado.

**Reapresentação do mesmo ato sob outro protocolo.** Um "ato" é identificado por ISIN, data de aprovação e data-com. A data de pagamento fica de fora de propósito: mudar o cronograma é o motivo mais comum de reapresentar. Quando o mesmo ato aparece em versões diferentes do formulário, sob protocolos diferentes:

1. as linhas da **versão maior** são as que valem;
2. cada linha de versão menor é pareada com a linha da versão maior de **valor mais próximo**, desde que a diferença seja de até **10 %**, uma para uma;
3. a linha pareada da versão menor fica `cancelado`, apontando para a que a substituiu.

A ordem de chegada não importa: uma versão menor que chegue depois já nasce cancelada.

### Linhas do mesmo documento nunca são duplicatas

Um único documento pode trazer várias linhas iguais que são proventos diferentes: parcelas de mesmo valor com datas de pagamento diferentes, ou o mesmo valor para períodos-base diferentes. O Didi nunca trata duas linhas do mesmo documento como duplicata uma da outra.

### O que a regra deixa para uma pessoa

A regra não decide, e deixa os dois eventos `confirmado`, quando:

- a linha da versão menor não tem par dentro dos 10 % (ou a linha mais próxima já foi usada por outra);
- dois eventos têm mesmo ISIN, data-com e data de pagamento, e valores quase iguais (diferença de até 0,01 %), mas vêm da mesma versão do formulário ou não têm documento.

Mesma versão sob protocolos diferentes não é reapresentação: são formulários distintos do mesmo dia (um para o dividendo, outro para o JCP, por exemplo), e ambos valem. Eventos manuais e do detector nunca entram no pareamento.

Esses casos exigem ler os documentos. Nenhuma regra automática resolve: às vezes é uma correção de valor, às vezes são dois proventos do mesmo ato.

### `events dedup`

```sh
didi events dedup --dry-run     # mostra o que seria feito, sem alterar nada
didi events dedup               # aplica
```

`dedup` aplica as mesmas regras à base inteira. Ele existe para bases carregadas por uma versão do Didi anterior a essas regras, e pode ser rodado quantas vezes você quiser: a segunda execução não muda nada. Com `--dry-run`, nem a base nem a revisão mudam.

Saída ilustrativa:

```text
dry run: nothing was changed; the counts say what `didi events dedup` would do
3 duplicate group(s), 3 exact duplicate(s) cancelled, 5 event(s) replaced by a refiling of the same act, 0 line(s) of one document restored, 1 pair(s) already reviewed as distinct, base revision 412
review BRXXXXACNOR1 com 2025-12-19 pay 2026-01-15: #1312 1.20000000000 vs #1313 0.63000000000 — same act refiled (version 1 → 2) but values differ by 47.5% or the refiled line is already taken: not paired (settle with: didi events cancel ID --reason ... | didi events distinct ID_A ID_B --reason ...)
```

Cada linha `review` é um par que a regra não decide. "Restored" são linhas de um mesmo documento que uma versão antiga do comando cancelou por engano e que voltam a `confirmado`.

### Resolver um par

Abra os dois PDFs e decida. Eles ficam em `~/.didi/originals/cvm`, com o nome `PROTOCOLO-vVERSÃO.pdf`; a coluna DOC de `didi events list` traz o id do documento, e `didi --json events docs --status imported` mostra, para cada id, o protocolo, a versão e o caminho do arquivo (`stored_path`).

```sh
# é o mesmo provento, com o valor corrigido: cancele o que não vale
didi events cancel 1312 --reason "formulário v2 corrige o valor por ação; mesmo período-base"

# são dois proventos de verdade: registre que o par foi revisado
didi events distinct 1312 1313 --reason "períodos-base diferentes: anual e quarto trimestre"

# mudou de ideia: devolva o par às regras
didi events distinct 1312 1313 --reason "revisão equivocada" --withdraw
```

`distinct` não altera os eventos: grava na trilha de auditoria que os dois são proventos distintos, e o par deixa de ser pareado pela regra e de aparecer na lista de revisão. Exige dois eventos diferentes, do mesmo ISIN, ambos `confirmado`. A marca vale para o par, não para o ato: outra linha que apareça depois segue as regras.

### O que a cobertura diz

| Campo em `didi events coverage` | Significado |
| --- | --- |
| `unsettled refiled acts` (`unsettled_refiled_acts` no JSON) | Atos com reapresentação ainda em aberto: linhas que o `dedup` substituiria, ou pares que ninguém revisou. Enquanto for maior que zero, o mesmo provento pode estar contado duas vezes, e uma linha `gap:` avisa que yields e proventos acumulados podem estar superestimados |
| `reviewed pairs` (`reviewed_pairs`) | Pares que uma pessoa declarou distintos com `events distinct` |
| Nota de documentos pendentes | Quantos documentos da CVM não puderam ser lidos, por ano de entrega. Os proventos declarados só neles faltam na base, o que **subestima** proventos e retornos ajustados em torno dessas datas |

As duas lacunas puxam em sentidos opostos: reapresentação em aberto conta a mais, documento pendente conta a menos. O ideal é `unsettled refiled acts` em zero e a lista de pendentes conhecida.

## Série ajustada

```sh
didi adjusted PETR4 --from 2024-01-01
didi query PETR4 --adjusted --from 2024-01-01      # o mesmo comando
didi adjusted PETR4 --mode stock --all
```

A série ajustada responde: "quanto valeria, em termos de hoje, o preço daquele dia?". Ela multiplica os preços anteriores a cada data ex por um fator, de trás para a frente, de modo que a série fique contínua.

| Evento | Fator aplicado aos preços anteriores à data ex |
| --- | --- |
| Dinheiro | `(Pcom − D) / Pcom`, onde `Pcom` é o fechamento do próprio papel na data-com e `D` o provento bruto (multiplicado pelo `fatcot` da linha). Vários proventos com a mesma data ex formam um único fator |
| Desdobramento, bonificação, grupamento | quantidade antiga / quantidade nova |

As quantidades negociadas são ajustadas só pelos eventos sobre ações; o volume financeiro não muda.

### Modos

| `--mode` | Aplica | Use para |
| --- | --- | --- |
| `all` (padrão) | Eventos sobre ações e proventos em dinheiro | Comparar retornos incluindo o que foi distribuído |
| `stock` | Só desdobramento, grupamento e bonificação | Ver o preço contínuo, sem embutir proventos |

### Flags

| Flag | Efeito |
| --- | --- |
| `--from`, `--to` | Intervalo de datas, inclusivo |
| `--mode all\|stock` | Modo de ajuste |
| `--strict` | Falha se algum trecho não puder ser ajustado |
| `--bdi`, `--market` | Filtros de código BDI e de tipo de mercado |
| `--limit`, `--cursor`, `--all` | Paginação: linhas por página, continuar de um cursor, ou seguir até o fim |

Saída ilustrativa:

```text
DATE        TICKER  CLOSE  FACTOR        ADJ CLOSE  ADJ OPEN   ADJ HIGH   ADJ LOW    QTY      ADJ QTY
2024-01-02  XXXX4   20.00  0.9000000000  18.000000  17.910000  18.180000  17.820000  1000000  1000000
2024-01-03  XXXX4   20.40  0.9000000000  18.360000  18.000000  18.450000  17.990000  1200000  1200000
2 rows · mode all · revision 412 · 1 event(s) applied
  event #1150 dividendo BRXXXXACNPR1 ex 2024-04-17 value 2.00000000000 factor -
```

A resposta sempre lista os eventos usados (`events_used` no JSON), o modo e a revisão.

### Trechos não ajustáveis (`unadjustable`)

Às vezes um evento não pode virar fator:

- provento em dinheiro sem cotação do papel na data-com;
- moeda da cotação diferente da moeda do evento;
- evento em dinheiro sem valor, ou evento sobre ações sem fator;
- proventos que somam o fechamento da data-com ou mais.

Nesse caso o Didi **não chuta**. Todas as linhas anteriores à data ex desse evento saem com `adjustable=false` e sem preços ajustados (na tabela, `(n/a)` na coluna FACTOR), e a resposta lista o trecho em `unadjustable`, com o motivo e o id do evento:

```text
  unadjustable 2019-01-02 → 2021-06-28: no observation of this instrument on com date 2021-06-28 (event #77)
```

Com `--strict`, qualquer trecho assim transforma a consulta em erro, o que é útil em scripts que não podem seguir com uma série parcial.

### Recorte (`clipped`)

Os indicadores, os sinais e as comparações que usam a série ajustada não misturam linhas ajustadas com não ajustadas. Quando há um trecho não ajustável, eles calculam só sobre o trecho ajustável mais recente e declaram `clipped: true`, com o motivo em `clip_reason` e o intervalo de fato usado em `covered`. Um resultado recortado cobre **menos** do que você pediu; confira o intervalo antes de usar o número. Veja [Indicadores e benchmarks](analytics.md).

### O que a série ajustada não é

- **É uma visão derivada.** Nada dela é gravado: é recalculada a cada consulta a partir da série bruta e dos eventos `confirmado`. Se um evento for confirmado, corrigido ou cancelado, os valores ajustados mudam; a `revision` e a lista de eventos usados dizem com o que o cálculo foi feito. A série bruta nunca muda (`didi query` sem `--adjusted`).
- **Não é retorno total líquido.** Os proventos entram pelo valor bruto, sem imposto e sem reinvestimento.
- **Depende da cobertura.** Antes de outubro de 2022 só entram os proventos que você cadastrou; para FIIs, BDRs e ETFs, só o que você importou. Um período sem eventos na base é ajustado como se nada tivesse sido distribuído.
- Propostas (`proposto`) são ignoradas até serem confirmadas.

## Veja também

- [Fontes de dados, limites e aviso legal](data-sources.md)
- [Indicadores, benchmarks e retorno real](analytics.md)
- [Carteira](portfolio.md): como os eventos confirmados entram na posição e nos proventos estimados
- [Referência da CLI](cli.md)
- [PRD da Fase 6 — eventos corporativos](../design/PRD-F6-EVENTOS.md): o raciocínio por trás das regras (§6 e §14)
