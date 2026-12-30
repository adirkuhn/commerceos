<!-- source: e7769e208848 -->
# Imagens dos produtos no WooCommerce

O CommerceOS envia as imagens de um produto ao WooCommerce junto com o produto. Esta página explica quais imagens cada produto do WooCommerce recebe.

## Quais imagens um produto recebe

Como um produto com variações vai para o WooCommerce é definido no produto, em **Sincronizar variações como variações do WooCommerce**.

- **Desligado (o padrão): cada variação é um produto próprio no WooCommerce.** Esse produto mostra só as imagens da variação, nunca as das outras variações, para o cliente não achar que pode escolher outra variação ali:
  - Uma variação com uma imagem escolhida para ela (a imagem na variação) recebe só essa imagem.
  - Uma variação sem imagem escolhida, ou cuja imagem foi apagada, recebe as imagens do produto que nenhuma outra variação escolheu. Se todas foram escolhidas por outras variações, recebe a primeira imagem do produto.
- **Ligado: um produto no WooCommerce com uma variação para cada variação.** Esse produto mantém todas as imagens do produto.
- **Um produto com uma só variação** mantém todas as imagens, com a imagem escolhida da variação primeiro.

Escolher ou trocar a imagem de uma variação sincroniza o produto inteiro, então as imagens das outras variações também são atualizadas.

Imagens removidas à mão no WooCommerce voltam na próxima sincronização: mude as imagens no CommerceOS.

## Depois de atualizar

Os produtos que já estão na loja recebem as novas imagens na próxima sincronização. Para corrigir todos de uma vez, veja o comando em [Implantação](deploy.md#after-releasing-woocommerce-image-fixes) (em inglês).
