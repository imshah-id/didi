# Fontes de dados, limites e aviso legal

**Idioma:** Português · [English](../en/data-sources.md)

Esta página diz de onde vem cada dado do Didi, como ele chega à sua máquina, o que cada fonte não cobre e quais são as suas responsabilidades ao usá-las. Termina com o aviso legal do projeto. Leia antes de confiar em um número e antes de ligar qualquer download automático.

## O essencial

- **O repositório e o binário não contêm nenhum dado de mercado.** Não há cotações, proventos nem taxas embutidos.
- Todo dado é **buscado ou importado por você**, para a sua máquina, e fica no diretório de dados local (`~/.didi`, ou `$DIDI_HOME`, ou `--data DIR`).
- **Você é responsável por cumprir os termos de uso de cada fonte.** O Didi é uma ferramenta; o acesso às fontes é feito por você e em seu nome.
- **O Didi não é afiliado à B3, à CVM nem ao Banco Central do Brasil**, nem endossado por eles.
- O Didi só acessa a rede quando você roda um comando que pede isso: `didi update --download`, `didi events update` e `didi rates update` (e `didi update` com `--events` ou `--rates`). As consultas, o servidor MCP e a API HTTP nunca buscam dados fora.

## Visão geral

| Fonte | O que o Didi usa | Como chega | Comando |
| --- | --- | --- | --- |
| B3, séries históricas (COTAHIST) | Cotações diárias do mercado à vista | Você baixa o arquivo e importa; download automático opcional só dos diários | `didi import`, `didi update` |
| CVM, Portal de Dados Abertos | Índice IPE e PDFs "Relatório de Proventos": proventos em dinheiro de companhias abertas | Download pelo comando | `didi events update` |
| Banco Central, SGS | Séries CDI, SELIC e IPCA | Download pelo comando | `didi rates update` |
| B3, Área do Investidor | Seus extratos de Negociação e de Movimentação | Você exporta e importa | `didi portfolio import --format b3` |
| Você | Eventos e movimentações cadastrados à mão ou por CSV | Linha de comando ou arquivo | `didi events add`, `didi events import-csv`, `didi portfolio add`, `didi portfolio import` |

Todo arquivo importado é identificado pelo SHA-256 do conteúdo, registrado no histórico de cargas (`didi imports`) e copiado para `~/.didi/originals`, de modo que cada número da base aponta para o arquivo de onde veio.

## B3: arquivos COTAHIST

### O que é

A B3 publica as séries históricas de cotações em arquivos de texto de largura fixa chamados COTAHIST. Há três granularidades:

| Arquivo | Conteúdo |
| --- | --- |
| Anual, `COTAHIST_A<ano>.ZIP` (ex.: `COTAHIST_A2024.ZIP`) | Um ano inteiro |
| Mensal, `COTAHIST_M<mês><ano>.ZIP` (ex.: `COTAHIST_M032026.ZIP`) | Um mês |
| Diário, `COTAHIST_D<dia><mês><ano>.ZIP` (ex.: `COTAHIST_D02032026.ZIP`) | Um pregão |

O Didi lê o `.ZIP` direto (não precisa extrair) ou o `.TXT`.

### O que o Didi guarda

Do arquivo, entram as cotações do **mercado à vista** (tipo de mercado `TPMERC = 010`), de todos os códigos BDI: ações, units, FIIs, ETFs, BDRs. Os registros de outros mercados (opções, termo, futuro) são contados como "fora do escopo" e não são guardados.

Para cada papel e pregão ficam os preços de abertura, máximo, mínimo, médio e fechamento, melhores ofertas, quantidade e volume, além dos campos de identificação do próprio arquivo (ticker, ISIN, especificação, código BDI, moeda e fator de cotação). Os conceitos estão em [Conceitos](concepts.md).

### Como importar

```sh
# 1. baixe o arquivo na página de séries históricas da B3
# 2. importe
didi import ~/Downloads/COTAHIST_A2024.ZIP

# ou deixe os arquivos em ~/.didi/incoming e rode
didi update
```

A carga é atômica (uma falha no meio não deixa nada na base), o mesmo arquivo importado de novo é um `noop`, e uma observação que chega com valor diferente do que já existe vira um **conflito** registrado: o dado existente fica até você decidir com `didi resolve`.

### Download automático (opcional)

```sh
didi update --download
```

Por padrão o Didi **não baixa nada da B3**. Com `--download`, e só com ele, o comando busca os arquivos **diários** que faltam. O comportamento, como está no código:

| Aspecto | O que acontece |
| --- | --- |
| O que é baixado | Somente arquivos diários, do endereço público de séries históricas da B3 (`bvmf.bmfbovespa.com.br/InstDados/SerHist/`) |
| Quais dias | Os dias úteis depois da última observação da base, mais os dias úteis sem nenhuma observação nos 10 dias corridos anteriores (para pegar arquivos publicados com atraso) |
| Ritmo | Uma requisição por vez, com pausa de 700 ms entre elas |
| Identificação | `User-Agent` `didi/<versão> (personal historical-quotes base)` |
| Limite por execução | Recusa se o intervalo passar de 30 dias úteis (`--max-days`) e sugere importar um arquivo mensal ou anual |
| Arquivo ausente | Feriado ou arquivo ainda não publicado aparece como "not available", não como erro |
| Repetição | Um diário já importado, ou já presente em `~/.didi/incoming`, não é baixado de novo |
| Base vazia | Não baixa: importe um arquivo anual primeiro, ou informe `--from` |

A página de cotações históricas da B3 traz restrições à coleta automatizada. O download do Didi foi feito para **uso pessoal**, equivalente a uma pessoa baixando os arquivos do dia, e não para coleta em massa. Mesmo assim, a decisão e a responsabilidade são suas: leia os termos de uso da B3 e, **na dúvida, baixe os arquivos manualmente** e use `didi import` ou `didi update` sem `--download`.

### Particularidades dos arquivos já tratadas

O leiaute oficial nem sempre é seguido à risca. O que o leitor já trata:

- **Contagem do trailer (`TOTREG`).** Nos anuais de 2025 em diante o total declarado conta só os registros de cotação; nos anuais anteriores e nos diários conta todas as linhas, com cabeçalho e rodapé. As duas formas são aceitas; qualquer outra recusa o arquivo.
- **Linhas em UTF-8 em arquivo Latin-1.** Algumas linhas isoladas vêm com um caractere acentuado em UTF-8, o que desalinha as colunas. Elas são convertidas quando têm exatamente os 245 caracteres do registro.
- **Anual do ano corrente.** O arquivo anual do ano em curso existe e é atualizado pela B3. Mensais e diários do mesmo período, importados por cima, viram duplicatas contadas, sem efeito.
- **Resposta que não é um arquivo.** No download, o servidor às vezes responde com uma página HTML no lugar do arquivo. Só um COTAHIST legível é aceito; o resto conta como "not available".
- **Registros que colidem dentro do mesmo arquivo.** Um arquivo com duas linhas diferentes para o mesmo papel e pregão é recusado inteiro: não dá para saber qual a fonte quis dizer.

### Limites

- **Os preços são nominais**: não ajustados por proventos, desdobramentos nem inflação. A série ajustada é uma visão derivada, descrita em [Eventos corporativos](events.md).
- **Ticker não é identidade permanente.** A mesma companhia pode aparecer sob códigos diferentes ao longo do tempo; o Didi não reconcilia trocas de ticker.
- **Dia sem linha não é zero.** Significa que não há observação daquele papel naquele pregão na base. Nada é preenchido.
- **A cobertura é a que você importou.** "Última cotação" é a última importada, não a última negociada. `didi status` e `didi coverage` dizem o que a base tem.
- Cada linha tem sua moeda e seu fator de cotação (`fatcot`: quando é 1000, o preço é de um lote de mil unidades). Linhas com fatores ou moedas diferentes não são diretamente comparáveis.

## CVM: Portal de Dados Abertos

### O que o Didi usa

1. O **índice IPE** (`ipe_cia_aberta_AAAA.zip`), o catálogo dos documentos entregues pelas companhias abertas. O Didi usa apenas as linhas da categoria "Relatório Proventos".
2. Os **PDFs do Relatório de Proventos** apontados pelo índice: o formulário em que a companhia declara cada provento, com ISIN, data de aprovação, data-com (último dia com direito), data de pagamento e valor bruto por ação.

Cada linha do formulário vira um evento em dinheiro confirmado, ligado ao documento de origem. O tipo (`dividendo`, `jcp`, `rendimento`) só é atribuído quando o texto do documento cita exatamente um deles; senão o evento fica como `provento_dinheiro`.

### Como chega

```sh
didi events update
```

O comando baixa os índices do ano atual e do anterior (ou os de `--years`) e os PDFs ainda não processados. As requisições são sequenciais, com pausa de 800 ms, identificadas por `User-Agent` e com uma conexão nova por requisição. Quando o servidor responde com algo que não é um PDF, o Didi tenta de novo algumas vezes; se não conseguir, o documento fica `unavailable` e é tentado outra vez na próxima execução. Com `--no-fetch`, nada é baixado.

Os índices ficam em `~/.didi/incoming/cvm` e os PDFs em `~/.didi/originals/cvm`.

### Limites

- **O formulário de proventos só é estruturado desde outubro de 2022.** Proventos anteriores não têm fonte no Didi, a não ser que você os cadastre.
- **Desdobramentos, grupamentos e bonificações não têm fonte estruturada.** Vêm do detector de saltos de preço (`didi events detect`) e só valem depois de confirmados por você.
- **FIIs, BDRs e ETFs não têm fonte automática de proventos.** Só existem na base se você importar (`didi events import-csv`).
- **Nem todo PDF pode ser lido.** Formulários fora do padrão e arquivos vazios servidos pela própria CVM ficam `pending`, com o motivo (`didi events pending`). O Didi não adivinha o conteúdo.
- **As companhias reapresentam formulários.** O Didi aplica regras para não contar o mesmo provento duas vezes e deixa para você os casos que a regra não decide. Veja [Reapresentações e duplicatas](events.md#reapresentações-e-duplicatas).
- Os valores são os **brutos** publicados; nenhum imposto é aplicado.
- O formulário também traz papéis que não estão na sua base de cotações (debêntures, por exemplo). Esses eventos são guardados e contados como "orphan ISIN".

## Banco Central: SGS

O Sistema Gerenciador de Séries Temporais (SGS) do Banco Central publica séries em dados abertos. O Didi usa três:

| Série | Código SGS | Conteúdo | Para quê |
| --- | --- | --- | --- |
| `CDI` | 12 | Taxa diária, em % ao dia | Benchmark de renda fixa |
| `SELIC` | 11 | Taxa diária, em % ao dia | Benchmark de renda fixa |
| `IPCA` | 433 | Variação mensal, em % | Retorno real (deflacionado) |

```sh
didi rates update                       # CDI e IPCA
didi rates update --series CDI,SELIC,IPCA
didi rates coverage                     # o que a base tem de cada série
```

Na primeira vez, o comando busca cada série desde 01/01/2021; depois, só a partir de alguns dias antes do último ponto guardado. As requisições são sequenciais, com pausa de 500 ms, e a resposta original é guardada em `~/.didi/originals/bcb`. Um valor já guardado nunca é sobrescrito: se a fonte trouxer valor diferente para a mesma data, isso é contado como conflito e o valor existente fica.

Limites:

- O IPCA de um mês só é publicado no mês seguinte. Um cálculo de retorno real cuja janela termine em um mês ainda não publicado é **recortado** para o último mês disponível, e a resposta declara `clipped`.
- A série diária do CDI pode terminar um dia antes da base de cotações; as comparações usam só as datas comuns e dizem quais.
- **Índices de mercado não vêm de uma fonte de índices.** O Didi não consulta o Ibovespa nem outro índice: usa ETFs da sua própria base como aproximação (`BOVA11` para o Ibovespa, `SMAL11`, `IVVB11`, `DIVO11`), e declara isso na resposta. Um ETF tem taxa de administração e erro de acompanhamento; não é o índice.

Detalhes em [Indicadores, benchmarks e retorno real](analytics.md).

## B3: extratos da Área do Investidor

Os extratos de Negociação e de Movimentação são exportados **por você**, da sua conta, e importados com `didi portfolio import --format b3`. O Didi não se conecta à Área do Investidor nem a corretoras.

Os leiautes desses dois extratos foram implementados a partir da documentação e **ainda não foram validados contra arquivos reais**. Uma coluna desconhecida recusa o arquivo em vez de ser interpretada por palpite. Veja [Carteira](portfolio.md#extratos-da-área-do-investidor-da-b3).

## Lacunas conhecidas

`didi events coverage` (e o campo `known_gaps` nas respostas em JSON) declara as lacunas da base de eventos. As três primeiras valem para qualquer base; as duas últimas só aparecem enquanto a condição existir.

| Lacuna | Efeito |
| --- | --- |
| Proventos em dinheiro só são estruturados na CVM desde outubro de 2022 | O período anterior (a partir de janeiro de 2021) não tem fonte nesta base, a menos que você cadastre os eventos |
| Desdobramentos, grupamentos e bonificações não têm fonte estruturada | Dependem do detector de preços e de confirmação manual |
| Proventos de FIIs, BDRs e ETFs não têm fonte automática | Ausência de eventos significa "não importado", não "não pagou". Só os ISINs de ações são conferidos contra os documentos da CVM |
| N documentos da CVM não puderam ser lidos (com a contagem por ano de entrega) | Os proventos declarados só neles faltam: proventos e retornos ajustados ficam **subestimados** em torno dessas datas |
| N atos societários têm reapresentação ainda não resolvida | O mesmo provento pode estar contado duas vezes: proventos acumulados e yields podem ficar **superestimados**. Resolva com `didi events dedup`, `events cancel` ou `events distinct` |

Outros limites que valem para o conjunto:

- A base cobre só o que você importou, no período que você importou.
- Somente o mercado à vista é guardado.
- Trocas de ticker não são reconciliadas.
- Os resultados da carteira carregam premissas declaradas (aportes implícitos, proventos estimados, custos ausentes, cotações defasadas). Veja [Carteira](portfolio.md#premissas-declaradas-que-você-precisa-ler).

## Aviso legal

**O Didi fornece fatos e estatísticas derivadas, para uso pessoal.** Cotações, eventos e taxas são fatos com origem registrada; retornos, volatilidade, sinais e resultados de carteira são estatísticas calculadas a partir deles, com o método e as premissas declarados na resposta.

**O Didi não recomenda comprar, vender nem manter nenhum ativo.** Nada do que ele devolve é um sinal de compra ou de venda. Os sinais e a triagem descrevem condições factuais e datadas, e os critérios de uma triagem são sempre os que você escolheu; não há listas prontas nem pontuações. A decisão e o juízo são de quem usa. As razões estão no [ADR-0001](../design/adr/0001-recomendacoes.md).

**Não é aconselhamento de investimento** e não substitui um profissional habilitado. No Brasil, a recomendação de investimentos feita a terceiros é atividade regulada pela CVM; se você usar os dados do Didi para orientar outras pessoas, essas regras se aplicam a você.

**O Didi não apura imposto.** A carteira expõe insumos (vendas por mês e classe, resultado realizado, preço médio da carteira), não o valor devido. Ele não conhece suas operações em outras corretoras, isenções, compensação de prejuízos nem regras de day-trade. As razões estão no [ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md).

**Os dados podem estar incompletos ou errados.** As fontes têm lacunas e erros, os leitores de arquivos podem falhar, e a base só tem o que você importou. Confira o que for importante na fonte original.

**Não há garantia de nenhum tipo.** O software é distribuído sob a [licença MIT](../../LICENSE), "no estado em que se encontra", sem garantias e sem responsabilidade dos autores por perdas decorrentes do uso.

## Veja também

- [Eventos corporativos e série ajustada](events.md)
- [Carteira](portfolio.md)
- [Conceitos](concepts.md)
- [Solução de problemas](troubleshooting.md)
- [PRD do projeto](../design/PRD.md)
