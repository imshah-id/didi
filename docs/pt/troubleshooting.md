# Solução de problemas e perguntas frequentes

**Idioma:** Português · [English](../en/troubleshooting.md)

Esta página lista situações reais de uso do Didi, cada uma com o sintoma, a
causa e o que fazer. É para quem já tem uma base e encontrou uma mensagem ou
um resultado que não esperava. No fim há respostas curtas para as perguntas
mais comuns sobre o que o Didi faz e não faz.

As mensagens do Didi são em inglês; aqui elas aparecem como o programa as
imprime.

## Base e atualização

### A base está defasada

**Sintoma.** `didi status` mostra uma defasagem e sugere a atualização:

```
freshness     last trading day in base is 6 weekday(s) before today (2026-03-10)
hint: didi update --download
```

**Causa.** Faltam os arquivos diários desde o último pregão importado. A
contagem é de dias de semana e **inclui feriados**: o valor `1` numa
segunda-feira, depois de uma sexta normal, é esperado até o arquivo do dia ser
publicado.

**O que fazer.** Baixe os arquivos que faltam para `~/.didi/incoming` e rode
`didi update`, ou deixe o Didi buscá-los:

```sh
didi update --download
```

Lembre que `didi latest` e a avaliação da carteira usam a última cotação
**importada**; enquanto a base estiver defasada, os resultados também estão.

### Um dia útil ficou sem arquivo

**Sintoma.** A atualização informa dias não disponíveis:

```
window: 3 weekday(s) after 2026-03-02 · downloaded 2 · not available 1 (COTAHIST_D05032026.ZIP)
```

**Causa.** O servidor da B3 não tinha arquivo para aquela data: é feriado, ou
o arquivo ainda não foi publicado. Não é erro.

**O que fazer.** Nada, na maioria das vezes. A cada `didi update --download`,
os dias de semana sem observação nos cerca de dez dias anteriores ao último
pregão são verificados de novo, o que apanha arquivos publicados com atraso.
Se o dia teve pregão e o arquivo nunca aparece, baixe-o manualmente e importe
com `didi import`.

### O download foi recusado por causa do intervalo

**Sintoma.**

```
didi: updater: too many weekdays to download one by one; import a monthly or annual file first, or raise --max-days (47 weekdays since 2026-01-02)
hint: download COTAHIST_A<year>.ZIP or COTAHIST_M<mm><year>.ZIP manually into the incoming dir and run 'didi update' again
```

**Causa.** Há mais de 30 dias úteis entre a última observação e hoje. O Didi
não baixa dezenas de arquivos diários um a um quando um arquivo mensal ou
anual resolve com uma única requisição feita por você.

**O que fazer.** Baixe o mensal ou o anual, coloque em `~/.didi/incoming` e
rode `didi update`. Se preferir mesmo os diários, aumente o limite:

```sh
didi update --download --max-days 60
```

Numa base vazia a mensagem é outra (`the base is empty; import an annual file
first or pass --from`): comece por `didi import` de um arquivo anual.

### Conflitos na importação

**Sintoma.** A carga termina com conflitos, ou `didi status` mostra
`conflicts     N open`:

```
ok   COTAHIST_A2025.ZIP (COTAHIST.2025, generated 2026-01-05) #7 in 10.1s
     records 3400000 · accepted 12 · duplicated 1699000 · conflicted 3 · out of scope 1700985 · revision 7
     3 conflict(s) recorded; existing data kept. See: didi conflicts --import 7
```

**Causa.** O arquivo traz, para uma observação que já existe (mesmo
instrumento, mesmo dia), valores diferentes dos gravados. Acontece, por
exemplo, quando a B3 republica um arquivo corrigido. O Didi **mantém o dado
existente** e registra o conflito; nada é sobrescrito sem a sua decisão.

Observações repetidas com valores idênticos não são conflito: contam como
`duplicated`. É o caso normal de importar um mensal ou um diário por cima do
anual do mesmo ano.

**O que fazer.** Veja as diferenças:

```sh
didi conflicts --import 7
```

Saída ilustrativa:

```
#41 XPTO3/010/02 2025-06-12 — existing import #3 line 1520 vs incoming import #7 line 88412 — OPEN
   existing: preult=1015 voltot=204000000
   incoming: preult=1017 voltot=204340000
```

Só os campos que diferem aparecem, com os nomes das colunas do COTAHIST
(`preult` é o último preço, `voltot` o volume) e os valores inteiros como
estão gravados: os preços do arquivo têm duas casas decimais implícitas.

Depois decida, com exatamente uma das duas opções e um motivo, que fica na
trilha de auditoria:

```sh
# aceitar os valores novos
didi resolve --import 7 --accept-incoming --reason "B3 republicou o anual"

# ou manter os gravados e encerrar o conflito
didi resolve --conflict 41 --keep-existing --reason "valor conferido no boletim do dia"
```

`--import N` resolve todos os conflitos abertos daquela carga; `--conflict`
recebe ids separados por vírgula. `didi conflicts --all` mostra também os já
resolvidos. Se a mensagem for `stored observation changed since the conflict
was detected`, a observação mudou depois do registro do conflito: liste de novo
com `didi conflicts` e reavalie antes de decidir.

### O ticker não aparece

**Sintoma.** `no instrument "XPTO3" in the base`, ou `XPTO3: not in the base`
em `didi latest`.

**Causa.** Nenhum arquivo importado traz esse código no mercado à vista. Pode
ser um período não importado, ou o papel pode ter negociado sob outro código
(tickers não são identidades permanentes).

**O que fazer.** Procure pelo nome ou pelo ISIN com `didi search`, e confira o
período carregado com `didi coverage`. A mensagem `instrument known, no
observations in range` é outro caso: o instrumento existe, mas não no
intervalo pedido.

### O ticker tem mais de uma série

**Sintoma.**

```
didi: analytics: ticker matches more than one instrument; pass codbdi: ...
```

**Causa.** O mesmo ticker existe na base com mais de um código BDI; cada
combinação é uma série separada, e comandos que calculam sobre uma única série
(`indicators`, `signals`, `compare`, `real`) não escolhem por você.

**O que fazer.** Veja as séries com `didi search XPTO3` (coluna `BDI`) e passe
a que você quer:

```sh
didi indicators XPTO3 --bdi 02
```

Em `didi query` e `didi adjusted`, sem `--bdi`, as linhas de todas as séries
do ticker vêm juntas; use o filtro para não misturá-las. No MCP e na API HTTP
o parâmetro se chama `codbdi`.

## Eventos corporativos

### Não há eventos para um FII, BDR ou ETF

**Sintoma.** `didi events list XPTO11` responde `no events`, a série ajustada
é igual à nominal e os sinais de proventos aparecem como indisponíveis.

**Causa.** Proventos de fundos imobiliários, BDRs e ETFs **não têm fonte
automática**. Eles existem na base só se você os importou. Para esses papéis,
não haver eventos significa "não importado", não "não pagou nada".

**O que fazer.** Monte um CSV com os proventos e importe:

```sh
didi events import-csv rendimentos.csv --reason "Fundos.NET, consulta manual"
```

As colunas são `isin` ou `codneg`, `type`, `com_date`, `value` ou `factor` e,
opcionalmente, `ex_date`, `payment_date`, `approval_date` e `note`. O motivo é
obrigatório e deve dizer de onde vêm os números. Os eventos entram como
confirmados. Formato e exemplos em [Eventos corporativos](events.md).

### Faltam eventos anteriores a outubro de 2022

**Sintoma.** A série ajustada de uma ação não mostra proventos antigos, e os
indicadores de janelas longas ficam abaixo do esperado.

**Causa.** A CVM só publica os proventos em formato estruturado desde outubro
de 2022. Antes disso não há fonte automática. Desdobramentos, grupamentos e
bonificações também não têm fonte estruturada, em qualquer período.

**O que fazer.** Lance o que você precisa, com a origem no motivo:

```sh
didi events add --isin BRPETRACNPR6 --type dividendo --com 2021-08-16 --value 1.03 --reason "aviso aos acionistas da companhia"
```

Para eventos em ações, use o detector de saltos de preço e confirme as
propostas corretas:

```sh
didi events detect MGLU3
didi events confirm 12 --reason "AGE de 2024-05-24 aprovou grupamento 10:1" --factor 1/10
```

Os valores e identificadores acima são exemplos. `didi events coverage` lista
as lacunas conhecidas da sua base.

### Documentos ficaram pendentes

**Sintoma.** `didi events update` termina com `pending` maior que zero e
sugere `see: didi events pending`; `didi events coverage` traz uma linha `gap:`
dizendo quantos documentos da CVM não puderam ser lidos.

**Causa.** Há dois casos, que `didi events pending` separa na coluna `STATUS`:

| Status | Significado |
| --- | --- |
| `pending` | O documento foi obtido, mas o leitor não conseguiu extrair os proventos (formato inesperado). A coluna `NOTE` diz o motivo. |
| `unavailable` | O servidor da CVM não entregou o PDF. |

Os proventos declarados só nesses documentos **não estão na base**, o que
subestima as distribuições e os retornos ajustados em torno daquelas datas.

**O que fazer.**

- Depois de atualizar o Didi para uma versão com o leitor corrigido,
  reprocesse os pendentes:

  ```sh
  didi events update --retry-pending
  ```

- Se um provento específico faz falta, lance-o manualmente com
  `didi events add`, citando o documento no motivo.

`didi events docs --status pending` lista os mesmos documentos com filtro por
status.

### Proventos podem estar contados em dobro

**Sintoma.** `didi events coverage` mostra `unsettled refiled acts` maior que
zero (no JSON, `unsettled_refiled_acts`), ou um ticker exibe dois proventos
muito parecidos com a mesma data-com.

**Causa.** Companhias reapresentam o formulário de proventos. Quando a
reapresentação é do mesmo ato, ela substitui as linhas da versão anterior, que
ficam canceladas. Em alguns casos a regra não consegue decidir se duas linhas
são a mesma distribuição reapresentada ou duas distribuições de fato. Enquanto
houver casos em aberto, a mesma distribuição pode estar sendo contada duas
vezes.

**O que fazer.** Primeiro veja o que a deduplicação faria, sem alterar nada:

```sh
didi events dedup --dry-run
```

A saída traz as contagens e, para cada par que sobra para revisão, uma linha
`review` com os dois ids, os valores e a razão. Rode sem `--dry-run` para
aplicar as regras. Para cada par restante, consulte os documentos e decida:

```sh
# as duas linhas são a mesma distribuição: cancele a que não vale
didi events cancel 1234 --reason "reapresentação: o valor final é o do evento 1240"

# as duas distribuições existem: registre que são distintas
didi events distinct 1234 1240 --reason "dividendo e JCP aprovados na mesma AGO, valores diferentes"
```

Um par marcado como distinto deixa de aparecer na revisão e os dois eventos
continuam confirmados; `--withdraw` desfaz a marca. Os ids acima são exemplos.

### A série ajustada tem trechos não ajustáveis

**Sintoma.** `didi adjusted` mostra linhas com `(n/a)` e um rodapé como:

```
250 rows · mode all · revision 12 · 4 event(s) applied · 1 unadjustable stretch(es)
  unadjustable 2023-01-02 → 2023-04-19: no observation of this instrument on com date 2023-04-19 (event #310)
```

Em `didi indicators`, a linha `covered` traz `CLIPPED: N earlier
observation(s) could not be adjusted (see unadjustable); indicators start at
...`. Com `--strict`, `didi adjusted` falha em vez de devolver a série parcial.

**Causa.** Um evento não pôde ser transformado em fator, e tudo o que vem
antes dele fica sem ajuste. Os motivos possíveis:

| Motivo na mensagem | O que significa |
| --- | --- |
| `no observation of this instrument on com date ...` | Falta a cotação do instrumento na data-com, que é a base do fator. |
| `observation currency ... differs from event currency ...` | A moeda da cotação e a do evento são diferentes. |
| `cash event without value` | Provento sem valor por unidade. |
| `stock event without factor` | Desdobramento, grupamento ou bonificação sem fator. |
| `distributions are not smaller than the com-date close` | Os proventos somam o fechamento da data-com ou mais; o fator não faria sentido. |

**O que fazer.**

- Leia o resultado como ele é: os indicadores cobrem **só** o trecho em
  `covered`, o mais recente que pôde ser ajustado, e não a janela pedida.
- Se falta a cotação da data-com, importe o arquivo daquele período.
- Se o evento está incompleto ou errado, corrija-o com `didi events replace ID
  ...` (mesmas flags de `didi events add`), que cancela o evento e registra o
  corrigido no lugar.
- Se o problema vem de um provento e você só precisa tirar os degraus de
  desdobramentos, use `--mode stock`. Para calcular sobre a série nominal,
  `didi indicators --source raw`.

## Assistentes e paginação

### O servidor MCP não mostra as tools novas depois de atualizar

**Sintoma.** Você atualizou o Didi, mas o assistente continua listando as
tools antigas, ou não encontra uma tool descrita na documentação.

**Causa.** O cliente inicia o processo `didi mcp` e lê a lista de tools quando
se conecta. Um processo já aberto continua sendo o binário antigo.

**O que fazer.**

1. Reinicie o cliente (ou a conexão com o servidor MCP nele).
2. Confira se a configuração aponta para o binário que você atualizou: `go
   install` e `go build` gravam em lugares diferentes. `didi version` no
   caminho configurado tira a dúvida.
3. Se faltam só as tools de carteira (`get_portfolio_*`), veja se o servidor
   foi configurado com `--no-portfolio`, que as esconde de propósito.

### Erro de cursor depois que a base mudou

**Sintoma.**

```
didi: query: base revision changed since this cursor was issued; restart the query
```

Na API HTTP, a resposta é `409` com o código `revision_changed`.

**Causa.** Cada cursor de paginação é preso à revisão da base em que foi
emitido. Entre uma página e a seguinte, a base mudou (uma carga, um evento
confirmado, uma movimentação), e continuar misturaria dois estados.

**O que fazer.** Recomece a consulta do início, sem o cursor. Na CLI, `--all`
percorre todas as páginas de uma vez e reduz a chance de a base mudar no meio.
Evite rodar atualizações enquanto uma leitura longa e paginada está em curso.
Um cursor malformado ou cortado produz outro erro (`invalid cursor`): copie-o
inteiro.

## Carteira

Os comandos da carteira imprimem linhas `warning:` e marcas como `[implicit]`
e `[estimated]`. Elas não são erros: declaram as suposições por trás dos
números. As mais comuns:

| O que aparece | Causa | O que fazer |
| --- | --- | --- |
| `deposits ... (implicit X)` em `positions` e `performance`; `[implicit]` em `statement` | Uma compra foi registrada sem saldo de caixa suficiente, e o Didi presumiu um aporte da diferença na mesma data. | Se quiser o quadro fiel, registre os aportes reais: `didi portfolio add aporte 5000 --date 2024-03-01`. |
| `[estimated]` em `statement`; `estimated` em `income` | O provento foi estimado a partir do evento confirmado e da posição na data-com, e não informado por você. | Registre o que de fato chegou com `didi portfolio add provento_recebido TICKER --value V --date D`; ele substitui a estimativa correspondente. |
| `last quote is from ... (N weekdays before ...); valued at that close` | A última cotação do papel é mais antiga que a data de referência. | Atualize a base. Se o papel deixou de negociar, o aviso permanece e o valor é o do último fechamento. |
| `no quote in the base up to ...; not valued` | Não há cotação do papel até a data de referência. | Importe o período que falta; confira se o ticker ou o ISIN está correto. |
| `some buys/sells came without fees; average cost excludes them` | Compras ou vendas sem custos informados. O Didi nunca estima custos. | Informe `--fees` nas movimentações, se quiser o preço médio com custos. |
| `income estimate(s) come from events of the generic type 'provento_dinheiro' ... credited GROSS` | A fonte não disse se o provento era dividendo ou JCP, e a estimativa foi creditada pelo valor bruto. | Registre o valor recebido com `provento_recebido`. |
| `bonus event ... declares no unit value: cost unchanged` | Bonificação sem valor unitário declarado: as ações entram a custo zero. | Registre uma `transferencia_entrada` com o custo atribuído, como a mensagem indica. |

Se os números da carteira mudaram sem que você tenha lançado nada, compare a
revisão: posição, proventos e rentabilidade são derivados a cada consulta e
acompanham as cotações e os eventos confirmados da base. Mais em
[Carteira](portfolio.md).

## Perguntas frequentes

### O Didi recomenda investimentos?

Não. O Didi não recomenda comprar, vender ou manter, e nada do que ele
devolve é sinal de compra ou venda. Ele expõe fatos (cotações, eventos) e
estatísticas derivadas (indicadores, sinais); a triagem aplica critérios que
você escolhe, sem listas prontas. Qualquer conclusão é sua e não substitui um
profissional habilitado. A decisão e as razões estão no
[ADR-0001](../design/adr/0001-recomendacoes.md).

### O Didi calcula imposto?

Não. A carteira fornece insumos para o seu próprio trabalho, como
`didi portfolio sales` (vendas por mês e classe de ativo, com o resultado
realizado) e o preço médio, mas não apura o valor devido: ela não conhece os
totais entre corretoras, as isenções nem a compensação de prejuízos. O preço
médio é o da carteira registrada, que só coincide com o fiscal se ela contiver
todas as posições do mesmo CPF. Veja o
[ADR-0002](../design/adr/0002-carteira-custo-caixa-imposto.md).

### O repositório traz dados da B3?

Não. O repositório contém só o código; os testes usam arquivos sintéticos.
Você baixa os arquivos COTAHIST da B3 e os importa na sua máquina, e os dados
ficam no seu diretório de dados (`~/.didi`).

### Posso expor o Didi na rede?

Por padrão, não. `didi serve` escuta em `127.0.0.1:8777` e recusa um endereço
que não seja de loopback:

```
didi: httpapi: address is not loopback; pass --allow-remote to expose the API beyond this machine
```

Com `--allow-remote` o endereço é aceito, mas a API **não tem autenticação**:
qualquer pessoa que alcance o endereço lê tudo, inclusive a sua carteira. Se
for mesmo expor, acrescente `--no-portfolio` para servir só dados de mercado e
coloque a API atrás de um controle de acesso seu. A API é somente leitura. O
servidor MCP não abre porta de rede: fala por stdio com o cliente que o
iniciou. Detalhes em [API HTTP](http-api.md).

## Veja também

- [Conceitos e semântica](concepts.md)
- [Eventos corporativos](events.md)
- [Referência da CLI](cli.md)
- [Carteira](portfolio.md)
- [Cópia e restauração](backup.md)
