# Rendimentos de FIIs — estudo de fonte (UC-15)

**Data:** 08/11/2026 · **Status:** concluído; decisão aceita e alternativa D entregue no mesmo dia (`didi events import-csv`, F6.2)  
**Pergunta:** existe fonte estruturada, gratuita e permitida para o
rendimento por cota dos 666 FIIs da base, com data-base, de modo a estender
a Fase 6 (eventos + série ajustada) aos fundos imobiliários?

**Resposta curta: não, hoje.** O único conjunto estruturado e aberto (informe
mensal da CVM) tem o ISIN e cobre 2021 em diante, mas **não traz o
rendimento por cota**: as duas derivações possíveis concordam em 6 % dos
fundo-meses. O documento que traz o valor e as datas (Informe de Rendimentos
e Amortizações) existe no Fundos.NET, um sistema operado pela B3, fora dos
dados abertos. Recomendação: **não estender a F6 aos FIIs agora**; oferecer
importação manual de rendimentos por CSV e manter o estudo como gatilho para
quando a CVM publicar o informe de rendimentos em dados abertos.

## 1. Conjuntos avaliados (Portal de Dados Abertos da CVM)

Sete conjuntos respondem a "FII". Só um tem granularidade mensal e campos
financeiros: `fii-doc-inf_mensal` (Informe Mensal Estruturado), ZIP anual
2021–2026, três CSVs por ano (`geral`, `ativo_passivo`, `complemento`),
~11.800 fundo-meses em 2026. Os demais (DFIN, informes trimestral e anual,
cadastro de administradores, ofertas, medidas de fundos estruturados) não
têm distribuição por cota.

## 2. O que o informe mensal tem — e o que não tem

| Campo | Onde | Serve? |
| --- | --- | --- |
| `Codigo_ISIN` | geral | **Sim.** Casa com o `codisi` das observações: 424 dos 653 FIIs com ISIN na base aparecem em 2025–2026; 310 em 2021 |
| `Data_Referencia`, `Versao` | todos | Mês de referência e reapresentação (7 % dos registros são v2+) |
| `Quantidade_Cotas_Emitidas`, `Valor_Patrimonial_Cotas` | geral, complemento | Sim, para derivar por cota |
| `Rendimentos_Distribuir` | ativo_passivo | **Não é a distribuição.** É um saldo de passivo no fim do mês ("rendimentos a distribuir"): zero ou negativo em 2.845 de 6.400 fundo-meses avaliados; para alguns fundos coincide com o rendimento declarado (HGLG11: R$ 1,10 e depois 1,17; KNRI11: 1,10), para outros não (XPML11: de 0,49 a 1,12, e −0,05 em set/2026) |
| `Percentual_Dividend_Yield_Mes` | complemento | Declarado pelo fundo, **sobre o valor patrimonial da cota**, não sobre o preço: `DY × VP` concorda com `rendimentos ÷ cotas` em 64 % dos casos; `DY × preço de fechamento do mês` concorda em **6,2 %** (≤ 2 %) e 27 % (≤ 10 %) |
| Data-base, data ex, data de pagamento | — | **Não existem** no informe |
| Dicionário de dados | META | Descrições vazias para todos os campos financeiros |

Medição: 3.568 fundo-meses de 2025–2026 com as duas derivações positivas;
decis da diferença relativa: 3,5 %, 7,3 %, 11 %, 15 %, 19 %, 24 %, 31 %,
40 %, 65 %. Não há regra de tolerância que separe "certo" de "errado" sem
uma terceira fonte.

## 3. Onde está o dado certo

O **Informe de Rendimentos e Amortizações** (Fundos.NET) traz, por
distribuição: ISIN, data-base, data de pagamento, valor por cota, tipo
(rendimento/amortização), período de referência. É o análogo do Formulário
de Proventos das companhias — mas **não está no Portal de Dados Abertos**
(nenhum conjunto `fii-doc-*` o contém). O Fundos.NET
(`fnet.bmfbovespa.com.br`) é operado pela B3 para a CVM; a página pública
não expõe termos próprios (`/termosUso` responde 500; sem `robots.txt`) e o
domínio é da B3, cujos termos gerais vedam coleta automatizada. Tratar como
**vedado para programa**, útil para consulta manual — mesma posição adotada
para o site da B3 no estudo de eventos.

Fontes pagas (brapi Pro, HG Brasil) têm rendimentos de FII; mantêm-se
adiadas pelas mesmas razões do estudo anterior.

## 4. Alternativas

| | Alternativa | Veredito |
| --- | --- | --- |
| A | Importar do informe mensal como eventos `confirmado` com valor derivado | **Rejeitada.** 6 % de concordância; "confirmado" significaria inventar |
| B | Importar como `proposto` para confirmação manual | **Rejeitada na prática.** ~70 meses × 424 fundos ≈ 30 mil propostas; ninguém confirma isso |
| C | Importar `DY × VP` como **indicador descritivo** mensal (`fund_declared_yield_month`), sem gerar evento nem ajustar série | **Viável, valor baixo.** É o próprio número que o fundo declara; útil em `signals`, mas não permite série ajustada |
| D | Entrada manual de rendimentos por **CSV** (ISIN ou ticker, data-base, data de pagamento, valor), com a mesma disciplina de `events add` (motivo, auditoria, revisão) | **Recomendada.** Cobre quem acompanha poucos FIIs; o formato é o do Informe de Rendimentos, então uma exportação futura ou um copiar-e-colar do Fundos.NET entra sem conversão |
| E | Fundos.NET por programa | **Rejeitada** (domínio B3, coleta vedada) |

## 5. Decisão proposta

1. **Não estender a Fase 6 aos FIIs agora.** A cobertura de eventos segue
   declarando "FIIs fora do escopo" e `get_adjusted_history` continua
   devolvendo a série bruta deles sem fator.
2. Entregar **D** como fase curta (F6.2, "rendimentos manuais"): `didi events
   import-csv arquivo.csv --source manual --reason "..."`, colunas
   `isin|codneg, type, com_date, ex_date?, payment_date?, value`, validação
   igual à de `events add`, dedup por (ISIN, data-com, valor), eventos
   `confirmado` de origem `manual` com o arquivo preservado em `originals/`.
   Serve a FIIs e a qualquer provento que a CVM não tenha (jan/2021–set/2022
   das companhias, por exemplo).
3. Opcionalmente **C** como sinal descritivo mensal, só se houver demanda.
4. **Gatilho de revisão:** publicação do Informe de Rendimentos no Portal de
   Dados Abertos (conjunto `fii-doc-*` novo) ou mudança nos termos do
   Fundos.NET. Verificar a cada atualização do estudo de fontes.

## 6. Evidências

- `inf_mensal_fii_2026.zip`: 1,3 MB, 11.785 fundo-meses, colunas listadas
  acima; dicionário `meta_inf_mensal_fii.zip` com descrições vazias.
- HGLG11 (`BRHGLGCTF004`, CNPJ 11.728.688/0001-47): rend/cotas 1,1000 em
  fev–jun/2026 e 1,1700 em jul–set/2026; DY 0,0066–0,0071; VP ~166.
- XPML11 (`BRXPMLCTF000`): rend/cotas 1,1239, 0,5472, 0,4858, 1,0560,
  0,8431, 1,0192, 0,9822, **−0,0473** (set/2026).
- Concordância `rend/cotas` × `DY × preço`: 221 de 3.568 (6,2 %); × `DY × VP`:
  1.406 de 2.187 (64,3 %).
- Fundos.NET: `/fnet/publico/abrirGerenciadorDocumentosCVM` responde 200
  sem termos na página; `/termosUso` 500; sem `robots.txt`.

## 7. Referências

- CVM, conjunto Informe Mensal de FII: <https://dados.cvm.gov.br/dataset/fii-doc-inf_mensal>
- CVM, API CKAN: <https://dados.cvm.gov.br/api/3/action/package_search?q=fii>
- Fundos.NET (B3): <https://fnet.bmfbovespa.com.br/fnet/publico/abrirGerenciadorDocumentosCVM>
- Estudo anterior: [EVENTOS-CORPORATIVOS.md](EVENTOS-CORPORATIVOS.md) §5 item 6
