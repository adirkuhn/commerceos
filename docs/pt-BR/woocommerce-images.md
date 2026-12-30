<!-- source: 07eff383819b -->
# Imagens dos produtos no WooCommerce

O CommerceOS envia as imagens de um produto ao WooCommerce junto com o produto. Esta página explica quais imagens cada produto do WooCommerce recebe, e quando elas são enviadas.

## Quais imagens um produto recebe

Como um produto com variações vai para o WooCommerce é definido no produto, em **Sincronizar variações como variações do WooCommerce**.

- **Desligado (o padrão): cada variação é um produto próprio no WooCommerce.** Esse produto mostra só as imagens da variação, nunca as das outras variações, para o cliente não achar que pode escolher outra variação ali:
  - Uma variação com uma imagem escolhida para ela (a imagem na variação) recebe só essa imagem.
  - Uma variação sem imagem escolhida, ou cuja imagem foi apagada, recebe as imagens do produto que nenhuma outra variação escolheu. Se todas foram escolhidas por outras variações, recebe a primeira imagem do produto.
- **Ligado: um produto no WooCommerce com uma variação para cada variação.** Esse produto mantém todas as imagens do produto.
- **Um produto com uma só variação** mantém todas as imagens, com a imagem escolhida da variação primeiro.

Escolher ou trocar a imagem de uma variação sincroniza o produto inteiro, então as imagens das outras variações também são atualizadas.

Imagens removidas à mão no WooCommerce voltam na próxima sincronização: mude as imagens no CommerceOS.

## As imagens só são enviadas quando mudam

Uma sincronização só envia as imagens de um produto quando elas mudaram no CommerceOS: outras imagens, outra ordem ou outro título (texto alternativo). Uma mudança de preço, estoque ou texto não envia imagens, e o WooCommerce mantém as que tem.

Quando as imagens são enviadas, cada uma que a loja já tem vai pelo id da imagem no WooCommerce, então o WooCommerce usa o mesmo arquivo em vez de baixá-lo de novo. Só uma imagem que a loja nunca teve é enviada como arquivo. Uma imagem mostrada em vários produtos (variações enviadas como produtos próprios) é enviada uma vez.

- **Produtos enviados antes disto:** a primeira sincronização lê as imagens do produto no WooCommerce e assume as que têm o nome de arquivo da própria imagem (também com o `-1`, `-2`… ou `-scaled` que o WordPress acrescenta no fim). Nada é enviado de novo.
- **Uma imagem apagada no WordPress:** o WooCommerce recusa o id dela; ela é enviada mais uma vez e o novo id fica guardado.
- **Todas as imagens removidas no CommerceOS:** as imagens do produto também são removidas no WooCommerce. Um produto cujas imagens nunca foram enviadas pelo CommerceOS (por exemplo, um ligado a um produto que já estava na loja) mantém as imagens enquanto não tiver nenhuma no CommerceOS.
- Cada loja (conexão) tem os próprios ids de imagem.

## Limpar cópias antigas

Antes disto, cada sincronização enviava todas as imagens de novo, então a biblioteca de mídia do WordPress pode ter várias cópias de cada imagem (`<nome>.webp`, `<nome>-1.webp`, `<nome>-2.webp`…). O CommerceOS nunca apaga arquivos da biblioteca de mídia, e a API do WooCommerce não consegue.

1. Instale a versão e depois sincronize todos os produtos uma vez com o comando em [Implantação](deploy.md#after-releasing-woocommerce-image-fixes) (em inglês), para cada produto assumir uma cópia de cada imagem.
2. No WordPress, remova as cópias que nada usa, com um plugin de limpeza de mídia que liste arquivos não anexados ou um script do WP-CLI. Confira a lista antes de apagar: uma imagem também pode estar em um post ou uma página.

## Categorias

Um produto tem uma categoria no CommerceOS; na loja ele pode ter mais, como uma categoria "congelado" que decide a entrega refrigerada, ou uma página de temporada. Uma sincronização muda só a do CommerceOS e mantém as outras:

- **Categoria sem mudança:** a sincronização não envia categorias, e a loja mantém a lista dela.
- **Categoria mudou:** a categoria antiga do CommerceOS sai da lista do produto e a nova entra. As categorias adicionadas na loja ficam.
- **Categoria removida no CommerceOS:** só a do CommerceOS sai. Se for a única categoria do produto, ela fica, porque o WooCommerce daria ao produto a categoria padrão no lugar.
- **Primeira sincronização depois de atualizar:** nada é removido. A categoria do CommerceOS entra onde falta.
- **Uma categoria sem categoria correspondente na loja**, ou uma loja que não pode ser lida naquele momento: as categorias do produto ficam como estão.
- **Um produto novo** recebe a categoria do CommerceOS.

Cada loja (conexão) guarda o próprio registro da categoria que recebeu.

## Depois de atualizar

Os produtos que já estão na loja recebem as novas imagens, e assumem os ids das imagens, na próxima sincronização. Para fazer isso com todos de uma vez, veja o comando em [Implantação](deploy.md#after-releasing-woocommerce-image-fixes) (em inglês).
