# ADR-0001 — Recomendações de investimento

**Status:** aceita (08/11/2026) — decorrências (a), (b) e (c) aplicadas no mesmo dia; (b) = [PRD-F8-SINAIS.md](../PRD-F8-SINAIS.md), `didi signals` / `get_signals` · [Emenda 1](#emenda-1--triagem-por-sinais-14112026) proposta em 14/11/2026, aguardando aceite  
**Decisores:** Paulo Bortolotti  
**Contexto técnico:** Didi v0.4.0 — base de cotações, eventos corporativos,
série ajustada e indicadores, acessível por CLI, MCP, HTTP e `pkg/didi`.

## Contexto

Com indicadores prontos (retorno, CAGR, volatilidade, drawdown, médias
móveis) é natural a pergunta seguinte: "então, compro ou vendo?". Ela chega
por três portas, com riscos diferentes:

- **Assistente (MCP).** Um modelo de linguagem com acesso a `get_indicators`
  vai, se perguntado, opinar. A descrição das tools é hoje a única coisa que
  molda esse comportamento.
- **Plataforma futura.** Uma tela que mostra "PETR4 ▲ comprar" precisa de uma
  regra em algum lugar; a tentação é colocá-la no Didi, onde estão os dados.
- **Você, pela CLI.** Uso pessoal, sem terceiros.

Fatos que pesam:

1. **Regulatório.** Recomendar valores mobiliários a terceiros é atividade de
   analista de valores mobiliários (Resolução CVM 20/2021), com certificação,
   registro e deveres de disclosure. Uso pessoal não é alcançado; qualquer
   coisa que a plataforma mostre a outra pessoa, é.
2. **Epistêmico.** O Didi tem preço, proventos e estatísticas de preço. Não
   tem balanços, múltiplos, consenso, macro, nem o contexto do investidor
   (carteira, horizonte, tolerância a risco, impostos). Uma "recomendação"
   saída daqui seria uma regra técnica disfarçada de conselho.
3. **De produto.** O valor do Didi é ser a fonte em que se confia porque
   nunca inventa: ausência ≠ zero, nominal ≠ ajustado, proposto ≠ confirmado.
   Uma recomendação errada contamina essa confiança; uma certa não a aumenta.
4. **Técnico.** Toda a arquitetura separa *fato com proveniência* de
   *derivação declarada*. Recomendação seria uma terceira categoria — juízo —
   sem lugar natural no modelo.

## Alternativas consideradas

| | Alternativa | Prós | Contras |
| --- | --- | --- | --- |
| A | **Recomendações no Didi** (`get_recommendation` → comprar/manter/vender, por regras ou por modelo) | Responde à pergunta que o usuário faz; centraliza | Expõe o autor a 1; produz conselho sem os insumos de 2; quebra 3 e 4; o assistente passaria a citar "o Didi recomenda" como se fosse fato |
| B | **Sinais descritivos** no Didi, juízo fora dele | Fatos técnicos nomeados ("preço 12 % abaixo da SMA200", "drawdown de 24 % do topo", "yield 12 m de 9,1 %") com a mesma disciplina dos indicadores; a plataforma ou a pessoa decide o que fazer com eles; linguagem controlada nas tools MCP | Exige disciplina de vocabulário para não escorregar em "sinal de compra"; não resolve a pergunta "compro?" — e isso é intencional |
| C | **Nada além do que existe** | Zero risco | A pergunta continua chegando ao assistente sem nenhuma moldura; a plataforma vai inventar sinais ad hoc em cima do JSON |

## Decisão (proposta)

**B.** O Didi **não emite recomendações** de compra, venda ou manutenção, em
nenhuma porta, nem como opinião do assistente apresentada como saída do
sistema. O Didi **pode** expor *sinais descritivos*: afirmações factuais,
verificáveis e datadas sobre a série e os eventos, calculadas pela mesma
camada dos indicadores, com nome que descreve a condição e não a ação.

Regras:

1. **Vocabulário.** Sinais são nomeados pela condição (`below_sma200`,
   `drawdown_from_peak`, `trailing_yield_12m`, `new_52w_high`), nunca pela
   ação (`buy`, `sell`, `oversold`). Campos numéricos vêm com a janela e a
   data de referência.
2. **Sem agregação em veredito.** Não existe "score", "nota" ou "rating" que
   combine sinais; combinar é juízo e fica fora.
3. **Descrições das tools MCP** passam a dizer, explicitamente: o Didi não
   recomenda; se o usuário pedir uma recomendação, o assistente deve
   apresentar os fatos e deixar claro que qualquer conclusão é dele, não do
   sistema, e que não substitui um profissional habilitado.
4. **Plataforma.** Qualquer lógica de recomendação vive fora do módulo
   `didi` (outro pacote, outro repositório), consome `pkg/didi` ou a API
   HTTP e assume sozinha as responsabilidades de 1. O Didi não oferece hooks
   para "plugar" recomendações de volta na base.
5. **Uso pessoal pela CLI** segue livre: `didi indicators`, `didi adjusted`
   e eventuais `didi signals` mostram fatos; a interpretação é sua.

## Consequências

- Positivas: a fronteira "fato → derivação declarada → juízo (fora)" fica
  escrita e verificável em revisão de código; o risco regulatório da
  plataforma fica onde pode ser gerido (na plataforma); o assistente ganha
  uma moldura explícita em vez de improvisar.
- Negativas: a pergunta mais natural do usuário ("compro?") não tem resposta
  no Didi, por decisão; a plataforma terá de construir e justificar sua
  própria camada; sinais descritivos exigem revisão de nomes a cada adição.
- Trabalho decorrente (se aceita): (a) emenda nas descrições de
  `get_indicators`, `get_adjusted_history` e nas instruções do servidor MCP;
  (b) PRD curto para `didi signals` / `get_signals` com a lista inicial de
  sinais e o vocabulário permitido; (c) uma linha no README e no PRD §9
  ("fora do escopo: recomendações") apontando para esta ADR.

## Quando revisitar

- Se a plataforma passar a ter um analista habilitado respondendo por ela, a
  alternativa A pode ser reavaliada **na plataforma**, não no Didi.
- Se a base ganhar fundamentos (balanços, múltiplos) e benchmark, os sinais
  descritivos podem crescer — a regra do vocabulário continua.
- Se, na prática, o assistente ignorar a moldura e recomendar mesmo assim,
  a resposta é endurecer as instruções do servidor, não mover o juízo para
  dentro do Didi.

## Emenda 1 — Triagem por sinais (14/11/2026)

**Status:** proposta, aguardando aceite · **Motivo:**
[PRD-F12-TRIAGEM.md](../PRD-F12-TRIAGEM.md).

### Contexto

A regra 2 proíbe "score, nota ou rating que combine sinais". Ela foi escrita
quando todo sinal era consultado por ticker e não diz nada sobre uma
consulta que percorre **vários instrumentos** com o mesmo sinal. Em
14/11/2026 um assistente, pedido a montar uma carteira de dividendos,
declarou que não havia como partir da base e que precisaria consultar
ticker a ticker. Na prática isso leva o assistente a escolher de memória os
papéis que vai consultar: o universo passa a ser um juízo implícito e não
declarado, que é o que esta ADR quer evitar.

Falta dizer se filtrar e ordenar instrumentos por sinal é "agregação em
veredito".

### Decisão

Não é, dentro dos limites abaixo. A regra 2 passa a ler-se com este
complemento:

> **2-A. Triagem.** O Didi pode devolver o conjunto de instrumentos que
> satisfaz critérios sobre sinais, desde que:
>
> 1. cada critério compare **um** sinal com um limiar **informado por quem
>    chama**; critérios combinam-se apenas por conjunção (E);
> 2. a ordenação use **no máximo um** sinal, pedido pelo chamador e repetido
>    na resposta; sem pedido, a ordem é neutra (alfabética por ticker);
> 3. o Didi não ofereça limiares, critérios, listas ou combinações prontas,
>    em nenhuma porta, nem como exemplo executável na descrição das tools;
> 4. a resposta declare o universo avaliado e conte, com o motivo, os
>    instrumentos **não avaliados** por falta de dado — ausência não é zero
>    nem reprovação;
> 5. nomes de comandos, tools, parâmetros e campos sigam a regra 1; ficam
>    também proibidos `top`, `best`, `worst`, `rank`, `ranking`, `pick` e
>    `winner`.

Continua vedado, sem exceção: ordenar por mais de um sinal, ponderar
sinais, expressões aritméticas entre sinais, contagem de "critérios
atendidos" e qualquer número que resuma vários sinais em um.

### Por quê

- Um filtro sobre um sinal datado é uma pergunta factual com resposta
  verificável ("quais papéis têm yield 12 m ≥ 6 % em 06/11?"). O juízo está
  na escolha do critério, e o item 1 o mantém com quem chama.
- A linha entre consulta e veredito é a **combinação**: um sinal ordena
  fatos; dois sinais ponderados ordenam preferências.
- A ordem neutra por padrão (item 2) e a proibição de listas prontas (item
  3) impedem que o sistema tenha uma "lista do Didi" citável.
- O item 4 estende à triagem a regra do produto de nunca inferir em
  silêncio: um papel sem eventos na base não tem "yield zero".

### Consequências

- A regra 3 estende-se à tool de triagem: a descrição diz que o resultado é
  o conjunto que satisfaz critérios do chamador, que selecionar, pesar e
  concluir é do assistente, e repete a moldura de não recomendação.
- `CheckName` (F8) ganha os termos do item 5.
- Risco assumido: uma lista ordenada por yield será lida por alguns como
  "as melhores". A mitigação é de forma (colunas de contexto fixas, ordem
  neutra por padrão), não de proibição.
- Se, em uso, o assistente apresentar o resultado da triagem como seleção do
  sistema, vale o "Quando revisitar": endurecem-se as instruções; não se
  relaxa a emenda.

## Referências

- PRD §6 (semântica: nada inferido em silêncio) e §9 (fora do escopo:
  recomendações de investimento).
- PRD-F7 §2 (indicadores como derivação declarada).
- [CASOS-DE-USO.md](../CASOS-DE-USO.md), nota final sobre recomendação e
  execução de ordens.
- Resolução CVM 20/2021 (atividade de analista de valores mobiliários).
