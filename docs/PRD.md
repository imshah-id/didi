# Didi — base local de séries históricas da B3 e acesso por MCP

**Status:** rascunho para revisão  
**Data:** 08/11/2026  
**Entrega desta etapa:** definição do produto, sem implementação.

## 1. Problema

O usuário quer construir uma plataforma de investimentos e precisa de uma base
de séries históricas de ações que possa consultar e utilizar como fundamento
para futuras funcionalidades. Os arquivos disponibilizados pela B3 são uma
fonte possível, mas precisam ser interpretados, organizados e mantidos de forma
consistente para permitir consultas recorrentes.

O uso inicial é pessoal. Os dados e o processamento podem permanecer na máquina
do usuário, sem exigir infraestrutura hospedada. Além do acesso pela futura
plataforma, o usuário deseja um MCP que permita a assistentes executar operações
sobre a base.

## 2. Objetivo e solução proposta

Criar um produto local, desenvolvido em **Go**, que transforme arquivos históricos
da B3 em uma base consultável e exponha operações bem definidas por MCP.

O usuário deverá conseguir carregar arquivos, identificar os ativos e períodos
disponíveis, consultar preços e volumes e verificar a origem dos resultados.
A futura plataforma deverá poder reutilizar essas operações sem depender do MCP.

### Requisitos confirmados pelo usuário

- A implementação futura será em **Go**.
- O produto terá uma base de séries históricas de ações.
- Os arquivos disponibilizados pela B3 poderão ser utilizados como fonte.
- Haverá acesso a operações sobre os dados por MCP.
- O uso inicial será pessoal, com execução e armazenamento locais.
- O produto servirá de base para uma futura plataforma de investimentos.
- O trabalho atual se limita a este PRD.

### Propostas para a primeira versão

As escolhas abaixo delimitam um MVP para discussão; ainda não são decisões
aprovadas pelo usuário:

- Começar com observações diárias provenientes do COTAHIST.
- Receber arquivos locais ZIP/TXT como entrada inicial.
- Oferecer uma interface de linha de comando para administrar as cargas.
- Expor consultas pelo MCP, inicialmente usando transporte stdio.
- Preservar preços não ajustados e sua origem antes de adicionar indicadores.

### Defaults recomendados para as decisões em aberto

Para destravar o MVP, este PRD recomenda os defaults abaixo. **Aceitos pelo
usuário em 08/11/2026**; valem como decisão.

| Tema | Default recomendado | Por quê |
| --- | --- | --- |
| Universo de ativos | Todos os registros do **mercado à vista** (`TPMERC = 010`), independentemente do BDI (ações, units, FIIs, ETFs, BDRs, fracionário). Demais mercados (opções, termo, futuro) ficam fora, contabilizados como "fora do escopo" na carga. | O layout é idêntico para todo o mercado à vista; filtrar na ingestão economiza pouco e perde dados. Filtrar na consulta (por BDI/especificação) é barato e reversível. |
| Janela histórica | Arquivos anuais dos **últimos 5 anos completos + ano corrente**, expansível para trás sob demanda. | Volume gerenciável para validar carga e consultas; a B3 disponibiliza anuais desde 1986, então ampliar é só importar mais arquivos. |
| Armazenamento | **SQLite** embarcado, arquivo único, driver Go puro (sem CGO). | Zero infraestrutura, backup = copiar arquivo, suporte maduro em Go, suficiente para dezenas de milhões de linhas com índice por (instrumento, data). O núcleo de consultas isola o banco; trocar para DuckDB/Postgres no futuro não afeta os adaptadores. |
| Transporte MCP | `stdio`, cliente alvo inicial: Claude Desktop / Claude Code. | Uso local, sem rede, sem autenticação. |
| Atualização | Manual: o usuário baixa o arquivo (diário, mensal ou anual) e importa pela CLI. | A página da B3 restringe coleta automatizada; automatizar fica para depois, se houver fonte adequada. |

## 3. Usuários e jornadas

O usuário principal é o próprio desenvolvedor/investidor. Há dois consumidores
adicionais: o assistente conectado por MCP e a futura plataforma de investimentos.

**Carga inicial:** o usuário obtém um arquivo da B3, solicita sua importação,
acompanha o resultado e consulta a cobertura disponível.

**Atualização:** o usuário adiciona um arquivo de outro período ou com sobreposição
ao histórico existente. O produto identifica duplicações e sinaliza divergências
sem modificar dados silenciosamente.

**Consulta assistida:** o usuário pede ao assistente o histórico de um ativo. O
assistente verifica a cobertura e consulta o período, recebendo preços, volumes,
identificadores e informações suficientes para interpretar os valores.

**Integração futura:** a plataforma utiliza as mesmas operações de dados por uma
interface independente do protocolo MCP.

## 4. Histórias de usuário

1. Como usuário, quero importar arquivos históricos da B3 para construir minha base local.
2. Como usuário, quero escolher quais períodos carregar para controlar o tamanho e a cobertura da base.
3. Como usuário, quero importar um ZIP sem precisar descompactá-lo manualmente para simplificar a carga.
4. Como usuário, quero conhecer o resultado de cada carga para distinguir sucesso, duplicação e erro.
5. Como usuário, quero reimportar um arquivo sem duplicar observações para poder repetir operações com confiança.
6. Como usuário, quero combinar arquivos de períodos sobrepostos para atualizar a base sem inflar o histórico.
7. Como usuário, quero ser informado sobre cotações divergentes para decidir como tratar correções da fonte.
8. Como usuário, quero preservar a origem de cada cotação para conferir resultados e reproduzir cargas.
9. Como usuário, quero buscar ativos por código, nome ou identificador disponível para encontrar a série desejada.
10. Como usuário, quero consultar abertura, máxima, mínima, fechamento e volume por período para explorar o histórico.
11. Como usuário, quero ver a data da última observação disponível para avaliar a atualidade da base.
12. Como usuário, quero identificar a cobertura de cada ativo para perceber limitações antes de analisar os dados.
13. Como usuário, quero distinguir instrumentos e mercados para evitar misturar séries diferentes.
14. Como usuário, quero saber a moeda e a unidade dos preços para interpretar corretamente registros históricos.
15. Como usuário, quero consultar os dados por um assistente conectado ao MCP para reduzir trabalho manual.
16. Como consumidor MCP, quero resultados paginados e limites explícitos para consultar séries extensas sem truncamento silencioso.
17. Como desenvolvedor da plataforma, quero reutilizar as operações de consulta para manter uma única interpretação dos dados.
18. Como usuário, quero copiar e restaurar minha base para preservar meu histórico local.

## 5. Requisitos funcionais do MVP proposto

### RF-01 — Importação dos arquivos

Aceitar arquivos COTAHIST locais em TXT ou ZIP. Interpretar os registros conforme
o layout oficial e validar estrutura, campos necessários e integridade da carga.
Informar erros com referência ao arquivo e ao registro afetado.

O processamento deverá lidar com arquivos anuais sem exigir que todo o conteúdo
seja carregado em memória. Uma carga incompleta não poderá ficar disponível como
se tivesse sido concluída.

### RF-02 — Repetição e sobreposição

Identificar arquivos já processados e observações repetidas entre arquivos.
Reimportações idênticas não deverão alterar os resultados das consultas.

Quando houver valores diferentes para a mesma observação, o comportamento padrão
será sinalizar o conflito. Uma eventual substituição deverá ser uma operação
explícita, com histórico da alteração. O mecanismo dessa operação será definido
antes da implementação.

### RF-03 — Origem e reprocessamento

Preservar os arquivos originais e registrar identificação verificável do conteúdo,
data da importação e resultado da carga. Permitir relacionar uma cotação ao
arquivo e ao registro que a originaram.

Separar a data do pregão, a data de geração do arquivo quando disponível e a data
de importação. Esses eventos não são equivalentes.

### RF-04 — Identificação dos instrumentos

Disponibilizar os identificadores e classificações relevantes da fonte, incluindo
ticker, ISIN ou código interno, mercado, BDI e especificação quando presentes.

Não considerar o ticker uma identidade permanente nem inferir a classe do ativo
somente pelo seu sufixo.

**Identidade proposta da observação** (chave de deduplicação e detecção de
conflito):

```
(data_pregao, codneg, tpmerc, prazot, codbdi)
```

Dois registros com a mesma identidade e os mesmos valores são duplicatas; com a
mesma identidade e valores diferentes são um **conflito** (RF-02). O ISIN
(`codisi`) e a distribuição (`dismes`) são armazenados como atributos da
observação, não como parte da chave, para que uma correção de ISIN na fonte
apareça como conflito e não como observação nova. Essa chave será validada
contra um arquivo anual real antes de ser congelada.

Registros fora do universo escolhido (ver defaults na seção 2) deverão ter
tratamento explícito e contabilizado na carga.

### RF-05 — Consulta de séries

Consultar um ativo em um intervalo de datas, com filtros que permitam distinguir
identificadores e mercados quando necessário. Retornar os preços diários
disponíveis, quantidade negociada, volume financeiro e número de negócios.

Definir claramente os limites inclusivos do intervalo, a ordenação e a paginação.
Uma série parcial não poderá ser apresentada como resultado completo.

### RF-06 — Última observação e cobertura

Consultar a última observação importada de um ou mais ativos, sempre com sua data.
Apresentar o intervalo disponível, quantidade de observações e cobertura por
período e instrumento.

Uma data sem registro não deverá ser convertida em preço zero ou preenchida com
o último valor. A contagem de datas observadas, isoladamente, não comprova que
todos os pregões esperados estão presentes.

### RF-07 — Histórico de cargas

Consultar as cargas realizadas, sua origem e as contagens de registros aceitos,
repetidos, descartados conforme o escopo ou rejeitados. Falhas deverão deixar
diagnóstico suficiente para correção e nova tentativa.

**Revisão da base.** Cada carga concluída com sucesso (ou substituição explícita
de conflito) incrementa um número de revisão monotônico. Toda resposta de
consulta informa a revisão em que foi produzida. Isso permite que a paginação
detecte mudanças entre páginas e que o assistente saiba se os dados mudaram
entre duas chamadas.

### RF-08 — Operações MCP

O conjunto inicial proposto compreende:

| Operação (nome proposto) | Entradas principais | Resultado esperado |
| --- | --- | --- |
| `search_instruments` | Texto e filtros de mercado/identificação | Instrumentos observados na base |
| `get_price_history` | Ativo, intervalo e paginação | Série diária e contexto dos valores |
| `get_latest_quotes` | Lista de ativos | Última data disponível e cotação por ativo |
| `get_coverage` | Ativo e/ou filtros | Períodos e contagens disponíveis |
| `list_imports` | Filtros e paginação | Origem, resultado e histórico de importação |

Os contratos serão detalhados no desenho técnico. As operações deverão declarar
parâmetros, limites e erros, além de informar quando não houver dados para o
pedido. As **descrições das tools** deverão carregar os avisos da seção 6
(preços não ajustados, fator de cotação, moeda da época), pois são a única
fonte de contexto que o assistente terá ao interpretar os números.

No escopo proposto, o MCP consulta a base; a administração das cargas ocorre pela
interface local. A necessidade de operações de escrita via MCP será avaliada
separadamente.

### RF-09 — Cópia e restauração

Documentar como copiar e restaurar os dados e os arquivos de origem de maneira
consistente. A restauração deverá permitir retomar consultas e novas cargas.

## 6. Semântica e qualidade dos dados

O COTAHIST fornece preços na moeda e forma de cotação da época, sem os ajustes
por inflação e proventos descritos pela B3. Essa característica deverá acompanhar
os resultados apresentados ao usuário e ao assistente. [Fonte: B3](https://www.b3.com.br/pt_br/market-data-e-indices/servicos-de-dados/market-data/historico/mercado-a-vista/cotacoes-historicas/)

- Preservar a moeda de cada registro. Séries com moedas diferentes não poderão
  ser tratadas automaticamente como uma série monetária homogênea.
- Preservar o fator de cotação. Converter preço por lote para preço por unidade
  é uma transformação diferente de ajustar um preço por evento corporativo.
- Representar valores financeiros com precisão decimal explícita, sem perdas
  introduzidas por ponto flutuante binário ou pela serialização para o cliente.
- Diferenciar ausência de dados de valor zero, e volume financeiro de quantidade.
- Não apresentar preços brutos como rentabilidade total de um investimento.
- Manter identificadores históricos sem unir automaticamente mudanças de ticker.

As posições, escalas e classificações usadas na interpretação deverão ser
verificadas contra o [layout oficial do COTAHIST](https://www.b3.com.br/data/files/33/67/B9/50/D84057102C784E47AC094EA8/SeriesHistoricas_Layout.pdf).

## 7. Decisões e desenho técnico proposto

**Decisão confirmada:** linguagem Go para a implementação.

**Organização proposta:**

| Módulo | Responsabilidade |
| --- | --- |
| Leitura da fonte | Interpretar e validar o formato B3, isolando detalhes do layout |
| Ingestão | Coordenar cargas, duplicações, conflitos e rastreabilidade |
| Persistência | Guardar observações e metadados, garantindo consistência |
| Consultas | Aplicar filtros, paginação e regras de interpretação dos dados |
| Adaptador MCP | Expor as operações de consulta pelo protocolo |
| Interface local | Permitir administração das cargas e inspeção da base |

As regras de dados deverão permanecer independentes dos adaptadores. O núcleo
de consultas será reutilizável pela futura plataforma e testável sem uma sessão MCP.

O armazenamento deverá funcionar localmente e suportar consultas por instrumento
e período. O banco será escolhido após avaliar volume, padrão de consultas,
concorrência necessária, integração com Go e facilidade de distribuição.
Este PRD não aprova um banco ou biblioteca específicos.

A execução inicial não deverá depender de um serviço remoto. Depois de os dados
serem carregados, as consultas locais deverão funcionar sem acesso à internet.
O cliente MCP poderá ter suas próprias dependências externas.

## 8. Critérios de aceite e validação proposta

| Cenário | Resultado verificável |
| --- | --- |
| Importar arquivo real válido | Amostra de campos e contagens confere com a fonte |
| Reimportar o mesmo arquivo | Mesmas observações e mesmos resultados de consulta |
| Importar arquivos sobrepostos | Observações idênticas não são duplicadas |
| Encontrar valores conflitantes | Conflito informado, sem sobrescrita silenciosa |
| Interromper ou rejeitar uma carga | Dados parciais dessa carga não ficam disponíveis como concluídos |
| Consultar intervalo conhecido | Datas, preços, volumes e ordenação correspondem aos registros de origem |
| Consultar moedas ou fatores diferentes | Contexto preservado; nenhuma conversão implícita |
| Consultar ativo/período ausente | Resposta explícita de ausência de dados |
| Consultar série paginada | Todas as páginas recompõem o resultado, sem omissões ou repetições numa mesma versão da base |
| Conectar cliente MCP | Descoberta das operações, consultas e erros funcionam pelo transporte escolhido |
| Consultar sem rede | Base já carregada continua atendendo às consultas locais |
| Restaurar uma cópia | Consultas retornam o mesmo conteúdo e novas cargas continuam possíveis |

Os testes deverão observar comportamentos e resultados, sem depender da
organização interna do código. A cobertura proposta inclui leitura de arquivos,
ingestão, persistência, consultas e integração MCP.

Usar arquivos sintéticos para casos específicos e amostras reais para verificar a
aderência ao formato. Antes de aceitar o MVP, processar pelo menos um arquivo
anual completo do universo escolhido e registrar tempo de carga, memória e espaço
em disco. Metas numéricas de desempenho dependem do período e do hardware, ainda
não definidos. A leitura incremental deverá manter o uso de memória limitado.

Não há implementação aprovada ou suíte de testes de referência para esta etapa.
Os módulos, contratos e plano de testes serão revisados antes do desenvolvimento.

## 9. Fora do escopo do MVP proposto

- Interface gráfica, painel web ou aplicativo de investimentos.
- Dados em tempo real ou intradiários.
- Execução de ordens ou integração com corretoras.
- Carteiras e backtests (carteira definida depois na Fase 11:
  [PRD-F11](PRD-F11-CARTEIRA.md)).
- Recomendações de investimento — por decisão permanente, não só do MVP:
  [ADR-0001](adr/0001-recomendacoes.md).
- Apuração de imposto (ganho por mês, isenções, DARF, compensação de
  prejuízos) — por decisão permanente: [ADR-0002](adr/0002-carteira-custo-caixa-imposto.md).
- Indicadores técnicos e comparações de rentabilidade.
- Construção de séries ajustadas por eventos corporativos.
- Reconciliação automática de mudanças de ticker e reorganizações de emissores.
- Serviço hospedado, múltiplos usuários e acesso remoto ao MCP.
- Distribuição pública ou comercial dos dados.
- Consultas SQL arbitrárias pelo assistente.

Esses itens poderão originar novos requisitos após a validação da base e das
operações iniciais.

## 10. Dependências e decisões pendentes

Os temas abaixo têm default recomendado na seção 2 e só precisam de **veto ou
confirmação**: janela histórica, universo de ativos, armazenamento, transporte
MCP e modo de atualização.

Permanecem genuinamente em aberto:

| Tema | Definição necessária |
| --- | --- |
| Operações prioritárias | Confirmar as cinco tools propostas em RF-08 e se alguma precisa de cálculo (ex.: variação percentual) já no MVP |
| Substituição de conflito | Mecanismo da operação explícita de RF-02 (por arquivo inteiro? por observação? com justificativa?) |
| Capacidade | Hardware de referência e meta de tempo para carregar um arquivo anual |

A página de cotações históricas consultada em 08/11/2026 informa restrições à
coleta automatizada. A proposta inicial, portanto, recebe arquivos locais obtidos
pelo usuário. Um mecanismo automático de aquisição dependerá de uma fonte e de
condições adequadas; a disponibilidade dos arquivos não é tratada como autorização
de redistribuição na futura plataforma. [Fonte: B3](https://www.b3.com.br/pt_br/market-data-e-indices/servicos-de-dados/market-data/historico/mercado-a-vista/cotacoes-historicas/)

## 11. Definição de "MVP pronto"

O MVP está concluído quando **todos** os itens abaixo forem verdadeiros:

1. Pelo menos um arquivo anual real completo foi importado pela CLI, com tempo,
   memória e espaço em disco registrados.
2. Reimportar o mesmo arquivo não altera nenhuma consulta e a revisão da base
   não muda.
3. Importar um arquivo diário sobreposto ao anual produz zero duplicatas e
   reporta conflitos, se houver, sem sobrescrever.
4. As cinco tools MCP funcionam a partir do cliente escolhido, com descrições
   que carregam os avisos de semântica.
5. Todos os cenários da seção 8 têm teste automatizado passando.
6. O procedimento de cópia e restauração foi executado uma vez com sucesso.

## 12. Riscos conhecidos

| Risco | Impacto | Mitigação |
| --- | --- | --- |
| Layout do COTAHIST muda ou tem variações não documentadas | Carga rejeita ou interpreta errado | Validar posições contra o PDF oficial; testes com amostras reais de anos diferentes; falhar alto, nunca "corrigir" silenciosamente. **Materializado em 08/11/2026:** `TOTREG` dos anuais 2025+ conta só registros `01` (2021–2024 e diários contam todas as linhas); `A2026` tem uma linha com acento em UTF-8 num arquivo Latin-1. Ambos tratados no leitor com teste. |
| B3 republica arquivo anual com correções | Conflitos em massa | RF-02 já prevê; a operação de substituição explícita precisa ser confortável de usar para um arquivo inteiro |
| Chave de identidade proposta não é única na prática | Dedup errada ou conflitos falsos | Validar a chave contra um anual completo antes de congelar o schema (seção RF-04) |
| Volume maior que o esperado no SQLite | Consultas lentas | Índice (instrumento, data); núcleo isola o banco, permitindo trocar sem afetar adaptadores |
| Assistente interpreta preço bruto como retorno | Conclusões erradas para o usuário | Avisos nas descrições das tools e no payload de resposta |
| Restrições da B3 à coleta automatizada | Atualização continua manual | Aceito no MVP; reavaliar fonte quando houver necessidade |

## 13. Glossário

| Termo | Significado |
| --- | --- |
| **COTAHIST** | Arquivo de cotações históricas da B3, texto de largura fixa (245 caracteres), com registros de cabeçalho (`00`), cotação (`01`) e trailer (`99`). Publicado em versões diária, mensal e anual. |
| **Pregão** | Sessão de negociação; `data_pregao` é a data a que a cotação se refere. |
| **CODNEG** | Código de negociação (ticker), ex.: `PETR4`. Não é identidade permanente. |
| **TPMERC** | Tipo de mercado. `010` = à vista; outros códigos cobrem opções, termo, leilão, fracionário etc. |
| **CODBDI** | Código BDI, classifica o papel no boletim diário (ex.: `02` lote padrão, `12` FII, `96` fracionário). |
| **PRAZOT** | Prazo em dias do mercado a termo; vazio no mercado à vista. |
| **CODISI** | Código ISIN do papel. |
| **DISMES** | Número de distribuição do papel. |
| **FATCOT** | Fator de cotação: indica se o preço é por unidade (1) ou por lote de mil (1000). Converter para preço unitário não é "ajustar" o preço. |
| **Preço não ajustado** | Preço nominal da época, sem correção por proventos, desdobramentos, grupamentos ou inflação. É o que o COTAHIST fornece. |
| **Revisão da base** | Contador monotônico incrementado a cada carga concluída; identifica o estado dos dados em que uma consulta foi respondida. |
| **Observação** | Uma linha de cotação (um instrumento em um pregão) identificada pela chave de RF-04. |

## 14. Evolução

O plano de fases, marcos e critérios de saída está em [ROADMAP.md](ROADMAP.md).
As etapas de desenvolvimento dependem de solicitação explícita posterior.
