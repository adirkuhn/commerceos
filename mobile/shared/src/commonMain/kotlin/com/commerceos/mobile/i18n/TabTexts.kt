package com.commerceos.mobile.i18n

import com.commerceos.mobile.products.DiscountType
import com.commerceos.mobile.products.PriceProblem
import com.commerceos.mobile.products.PromotionProblem
import com.commerceos.mobile.products.RemoveReason
import com.commerceos.mobile.products.StockProblem
import kotlin.math.abs

/** The texts of the tabs, the + sheet and the account menu. */
interface TabTexts {
    val tabHome: String
    val tabOrders: String
    val tabProducts: String
    val tabExpiring: String

    val add: String
    val takePhotoHint: String
    val uploadFileHint: String
    val account: String
    val expiringTabSwitch: String

    val back: String
    val retry: String
    val cancel: String
    val save: String
    val confirmTitle: String
    val saveFailed: String
    val loadFailed: String
    val loadMore: String
    val changeSaved: String

    val all: String
    val searchOrders: String
    val noOrders: String
    fun orderCount(count: Long): String
    val beingPicked: String
    val beingPacked: String
    fun shipBy(date: String): String
    fun delivery(day: String, slot: String?): String
    val items: String
    val stockPending: String
    val notLinked: String
    val note: String

    val searchProducts: String
    val scanBarcode: String
    val barcodeHint: String
    val noProducts: String
    fun notFound(code: String): String
    val price: String
    val salePrice: String
    val saleEnds: String
    fun saleUntil(date: String): String
    val stock: String
    val generalStock: String
    fun lot(lot: String): String
    fun expires(date: String): String
    val noExpiry: String
    val noStockAccess: String
    fun unit(unitType: String): String
    val changePrice: String
    val recount: String
    val recountHint: String
    val newBatch: String
    val lotNumber: String
    val expiryDate: String
    val pickDate: String
    val clearDate: String
    val quantity: String
    val countedQuantity: String
    val warehouse: String
    fun confirmPrice(price: String, sale: String?): String
    val clearSearch: String
    val noOrdersHint: String
    fun itemCount(count: Long): String
    val noProductsHint: String
    fun totalStock(total: Long, unit: String): String
    val noStock: String
    val stockHint: String
    val addHint: String
    val remove: String
    val removeHint: String
    fun removeReason(reason: RemoveReason): String
    fun inStock(quantity: Long, unit: String): String
    fun afterChange(from: Long, to: Long, unit: String): String
    fun addAmount(quantity: Long, unit: String): String
    fun removeAmount(quantity: Long, unit: String): String
    val saveCount: String
    val less: String
    val more: String
    val newBatchHint: String
    fun priceProblem(problem: PriceProblem): String
    fun stockProblem(problem: StockProblem): String

    val createPromotion: String
    val promotionName: String
    fun discountType(type: DiscountType): String
    fun discountValue(type: DiscountType): String
    val startsOn: String
    val endsOn: String
    val activeNow: String
    val activeNowHint: String
    fun confirmPromotion(name: String, value: String, from: String, to: String?): String
    fun promotionProblem(problem: PromotionProblem): String
    val promotionCreated: String

    val nothingExpires: String
    fun window(days: Int, open: Int): String
    fun daysLeft(days: Int): String
    val markSeen: String

    /** An amount in minor units, in the language's way: €4.99 / € 4,99 / R$ 4,99. */
    fun money(minor: Long, currency: String): String
}

/** Formats minor units with two decimals, a decimal comma or point, and the currency's sign. */
fun formatMoney(minor: Long, currency: String, decimalComma: Boolean): String {
    val whole = (abs(minor) / 100).toString()
    val grouped = whole.reversed().chunked(3).joinToString(if (decimalComma) "." else ",").reversed()
    val cents = (abs(minor) % 100).toString().padStart(2, '0')
    val number = grouped + (if (decimalComma) "," else ".") + cents
    val sign = when (currency.uppercase()) {
        "EUR" -> "€"
        "USD" -> "$"
        "GBP" -> "£"
        "BRL" -> "R$"
        else -> currency.uppercase()
    }
    val minus = if (minor < 0) "-" else ""
    return if (decimalComma || sign.length > 1) "$minus$sign $number" else "$minus$sign$number"
}

private fun plural(count: Long, one: String, other: String) = if (count == 1L) one else other

object EnTabs : TabTexts {
    override val tabHome = "Home"
    override val tabOrders = "Orders"
    override val tabProducts = "Products"
    override val tabExpiring = "Expiring"

    override val add = "Add"
    override val takePhotoHint = "Scan pages with the camera and send them to Incoming"
    override val uploadFileHint = "Send a PDF or an image from this phone to Incoming"
    override val account = "Account"
    override val expiringTabSwitch = "Expiring tab"

    override val back = "Back"
    override val retry = "Try again"
    override val cancel = "Cancel"
    override val save = "Save"
    override val confirmTitle = "Save this change?"
    override val saveFailed = "Could not save. Check the connection and try again."
    override val loadFailed = "Could not load this. Check the connection and try again."
    override val loadMore = "Show more"
    override val changeSaved = "Saved."

    override val all = "All"
    override val searchOrders = "Search order number or customer"
    override val noOrders = "No orders to pick."
    override fun orderCount(count: Long) = plural(count, "1 order", "$count orders")
    override val beingPicked = "Being picked"
    override val beingPacked = "Being packed"
    override fun shipBy(date: String) = "Ship by $date"
    override fun delivery(day: String, slot: String?) = "Delivery $day" + (slot?.let { ", $it" } ?: "")
    override val items = "Items"
    override val stockPending = "Stock not taken yet"
    override val notLinked = "Not linked to a product"
    override val note = "Customer note"

    override val searchProducts = "Search products"
    override val scanBarcode = "Scan barcode"
    override val barcodeHint = "Point the camera at the product's barcode."
    override val noProducts = "No products found."
    override fun notFound(code: String) = "No product has the barcode $code."
    override val price = "Price"
    override val salePrice = "Sale price"
    override val saleEnds = "Sale ends"
    override fun saleUntil(date: String) = "until $date"
    override val stock = "Stock"
    override val generalStock = "General stock"
    override fun lot(lot: String) = if (lot.isBlank()) "Batch without lot" else "Lot $lot"
    override fun expires(date: String) = "Expires $date"
    override val noExpiry = "No expiry date"
    override val noStockAccess = "The stock could not be loaded."
    override fun unit(unitType: String) = if (unitType == "kilo") "g" else ""
    override val changePrice = "Change price"
    override val recount = "Recount"
    override val recountHint = "Count what is there; the difference is booked."
    override val newBatch = "New batch"
    override val lotNumber = "Lot number"
    override val expiryDate = "Expiry date"
    override val pickDate = "Pick a date"
    override val clearDate = "No date"
    override val quantity = "Quantity"
    override val countedQuantity = "Counted quantity"
    override val warehouse = "Warehouse"
    override fun confirmPrice(price: String, sale: String?) = "New price $price" + (sale?.let { ", sale price $it" } ?: ", no sale price") + "."
    override val clearSearch = "Clear search"
    override val noOrdersHint = "New orders show here as they come in."
    override fun itemCount(count: Long) = plural(count, "1 item", "$count items")
    override val noProductsHint = "Try fewer letters, or scan the barcode."
    override fun totalStock(total: Long, unit: String) = "Total $total$unit"
    override val noStock = "No stock"
    override val stockHint = "Tap a row to add, remove or recount."
    override val addHint = "Goods received into this stock."
    override val remove = "Remove"
    override val removeHint = "Damaged, lost or expired goods taken out."
    override fun removeReason(reason: RemoveReason) = when (reason) {
        RemoveReason.Damaged -> "Damaged"
        RemoveReason.Expired -> "Expired"
        RemoveReason.Lost -> "Lost"
    }
    override fun inStock(quantity: Long, unit: String) = "$quantity$unit in stock"
    override fun afterChange(from: Long, to: Long, unit: String) = "$from$unit → $to$unit"
    override fun addAmount(quantity: Long, unit: String) = "Add $quantity$unit"
    override fun removeAmount(quantity: Long, unit: String) = "Remove $quantity$unit"
    override val saveCount = "Save count"
    override val less = "One less"
    override val more = "One more"
    override val newBatchHint = "Goods received with their own lot and expiry date."
    override fun priceProblem(problem: PriceProblem) = when (problem) {
        PriceProblem.Missing -> "Enter a price, such as 4.99."
        PriceProblem.SaleAbovePrice -> "The sale price can't be above the price."
        PriceProblem.SaleEndWithoutSale -> "A sale end needs a sale price."
    }
    override fun stockProblem(problem: StockProblem) = when (problem) {
        StockProblem.NoWarehouse -> "Pick a warehouse."
        StockProblem.Quantity -> "Enter a whole number."
        StockProblem.Expiry -> "Enter the expiry date as YYYY-MM-DD."
        StockProblem.TooMany -> "That is more than there is."
    }

    override val createPromotion = "Create promotion"
    override val promotionName = "Name"
    override fun discountType(type: DiscountType) = when (type) {
        DiscountType.Percentage -> "Percent off"
        DiscountType.FixedAmount -> "Amount off"
        DiscountType.FixedPrice -> "Fixed price"
    }
    override fun discountValue(type: DiscountType) = when (type) {
        DiscountType.Percentage -> "Percent"
        DiscountType.FixedAmount -> "Amount off"
        DiscountType.FixedPrice -> "Price"
    }
    override val startsOn = "Starts"
    override val endsOn = "Ends"
    override val activeNow = "Active"
    override val activeNowHint = "Off saves it as a draft."
    override fun confirmPromotion(name: String, value: String, from: String, to: String?) =
        "$name: $value, from $from" + (to?.let { " to $it" } ?: ", no end") + "."
    override fun promotionProblem(problem: PromotionProblem) = when (problem) {
        PromotionProblem.Name -> "Give the promotion a name."
        PromotionProblem.Value -> "Enter a discount above 0 (at most 100 %)."
        PromotionProblem.Dates -> "The end can't be before the start."
    }
    override val promotionCreated = "Promotion created."

    override val nothingExpires = "Nothing expires soon."
    override fun window(days: Int, open: Int) = "$days days ($open)"
    override fun daysLeft(days: Int) = when {
        days < 0 -> "Expired"
        days == 0 -> "Expires today"
        else -> plural(days.toLong(), "1 day left", "$days days left")
    }
    override val markSeen = "Mark as seen"

    override fun money(minor: Long, currency: String) = formatMoney(minor, currency, decimalComma = false)
}

object NlTabs : TabTexts {
    override val tabHome = "Start"
    override val tabOrders = "Orders"
    override val tabProducts = "Producten"
    override val tabExpiring = "Houdbaarheid"

    override val add = "Toevoegen"
    override val takePhotoHint = "Scan pagina's met de camera en stuur ze naar Inkomend"
    override val uploadFileHint = "Stuur een pdf of afbeelding van deze telefoon naar Inkomend"
    override val account = "Account"
    override val expiringTabSwitch = "Tabblad Houdbaarheid"

    override val back = "Terug"
    override val retry = "Opnieuw proberen"
    override val cancel = "Annuleren"
    override val save = "Opslaan"
    override val confirmTitle = "Deze wijziging opslaan?"
    override val saveFailed = "Opslaan lukte niet. Controleer de verbinding en probeer het opnieuw."
    override val loadFailed = "Laden lukte niet. Controleer de verbinding en probeer het opnieuw."
    override val loadMore = "Meer tonen"
    override val changeSaved = "Opgeslagen."

    override val all = "Alle"
    override val searchOrders = "Zoek ordernummer of klant"
    override val noOrders = "Geen orders om te picken."
    override fun orderCount(count: Long) = plural(count, "1 order", "$count orders")
    override val beingPicked = "Wordt gepickt"
    override val beingPacked = "Wordt ingepakt"
    override fun shipBy(date: String) = "Verzenden vóór $date"
    override fun delivery(day: String, slot: String?) = "Bezorging $day" + (slot?.let { ", $it" } ?: "")
    override val items = "Artikelen"
    override val stockPending = "Voorraad nog niet afgeboekt"
    override val notLinked = "Niet gekoppeld aan een product"
    override val note = "Opmerking van de klant"

    override val searchProducts = "Zoek producten"
    override val scanBarcode = "Barcode scannen"
    override val barcodeHint = "Richt de camera op de barcode van het product."
    override val noProducts = "Geen producten gevonden."
    override fun notFound(code: String) = "Geen product heeft de barcode $code."
    override val price = "Prijs"
    override val salePrice = "Actieprijs"
    override val saleEnds = "Actie eindigt"
    override fun saleUntil(date: String) = "tot en met $date"
    override val stock = "Voorraad"
    override val generalStock = "Algemene voorraad"
    override fun lot(lot: String) = if (lot.isBlank()) "Partij zonder lotnummer" else "Lot $lot"
    override fun expires(date: String) = "Houdbaar tot $date"
    override val noExpiry = "Geen houdbaarheidsdatum"
    override val noStockAccess = "De voorraad kon niet worden geladen."
    override fun unit(unitType: String) = if (unitType == "kilo") "g" else ""
    override val changePrice = "Prijs wijzigen"
    override val recount = "Tellen"
    override val recountHint = "Tel wat er is; het verschil wordt geboekt."
    override val newBatch = "Nieuwe partij"
    override val lotNumber = "Lotnummer"
    override val expiryDate = "Houdbaarheidsdatum"
    override val pickDate = "Kies een datum"
    override val clearDate = "Geen datum"
    override val quantity = "Aantal"
    override val countedQuantity = "Geteld aantal"
    override val warehouse = "Magazijn"
    override fun confirmPrice(price: String, sale: String?) = "Nieuwe prijs $price" + (sale?.let { ", actieprijs $it" } ?: ", geen actieprijs") + "."
    override val clearSearch = "Zoekopdracht wissen"
    override val noOrdersHint = "Nieuwe orders verschijnen hier zodra ze binnenkomen."
    override fun itemCount(count: Long) = plural(count, "1 artikel", "$count artikelen")
    override val noProductsHint = "Probeer minder letters, of scan de barcode."
    override fun totalStock(total: Long, unit: String) = "Totaal $total$unit"
    override val noStock = "Geen voorraad"
    override val stockHint = "Tik op een regel om toe te voegen, af te boeken of te tellen."
    override val addHint = "Ontvangen goederen in deze voorraad."
    override val remove = "Afboeken"
    override val removeHint = "Beschadigde, verloren of verlopen goederen eruit."
    override fun removeReason(reason: RemoveReason) = when (reason) {
        RemoveReason.Damaged -> "Beschadigd"
        RemoveReason.Expired -> "Verlopen"
        RemoveReason.Lost -> "Verloren"
    }
    override fun inStock(quantity: Long, unit: String) = "$quantity$unit op voorraad"
    override fun afterChange(from: Long, to: Long, unit: String) = "$from$unit → $to$unit"
    override fun addAmount(quantity: Long, unit: String) = "$quantity$unit toevoegen"
    override fun removeAmount(quantity: Long, unit: String) = "$quantity$unit afboeken"
    override val saveCount = "Telling opslaan"
    override val less = "Eén minder"
    override val more = "Eén meer"
    override val newBatchHint = "Ontvangen goederen met een eigen lotnummer en houdbaarheidsdatum."
    override fun priceProblem(problem: PriceProblem) = when (problem) {
        PriceProblem.Missing -> "Vul een prijs in, zoals 4,99."
        PriceProblem.SaleAbovePrice -> "De actieprijs mag niet hoger zijn dan de prijs."
        PriceProblem.SaleEndWithoutSale -> "Een einddatum hoort bij een actieprijs."
    }
    override fun stockProblem(problem: StockProblem) = when (problem) {
        StockProblem.NoWarehouse -> "Kies een magazijn."
        StockProblem.Quantity -> "Vul een heel getal in."
        StockProblem.Expiry -> "Vul de houdbaarheidsdatum in als JJJJ-MM-DD."
        StockProblem.TooMany -> "Dat is meer dan er is."
    }

    override val createPromotion = "Promotie maken"
    override val promotionName = "Naam"
    override fun discountType(type: DiscountType) = when (type) {
        DiscountType.Percentage -> "Percentage korting"
        DiscountType.FixedAmount -> "Bedrag korting"
        DiscountType.FixedPrice -> "Vaste prijs"
    }
    override fun discountValue(type: DiscountType) = when (type) {
        DiscountType.Percentage -> "Percentage"
        DiscountType.FixedAmount -> "Bedrag korting"
        DiscountType.FixedPrice -> "Prijs"
    }
    override val startsOn = "Begint"
    override val endsOn = "Eindigt"
    override val activeNow = "Actief"
    override val activeNowHint = "Uit bewaart hem als concept."
    override fun confirmPromotion(name: String, value: String, from: String, to: String?) =
        "$name: $value, vanaf $from" + (to?.let { " tot en met $it" } ?: ", zonder einde") + "."
    override fun promotionProblem(problem: PromotionProblem) = when (problem) {
        PromotionProblem.Name -> "Geef de promotie een naam."
        PromotionProblem.Value -> "Vul een korting boven 0 in (hooguit 100 %)."
        PromotionProblem.Dates -> "Het einde mag niet voor het begin liggen."
    }
    override val promotionCreated = "Promotie gemaakt."

    override val nothingExpires = "Er verloopt binnenkort niets."
    override fun window(days: Int, open: Int) = "$days dagen ($open)"
    override fun daysLeft(days: Int) = when {
        days < 0 -> "Verlopen"
        days == 0 -> "Verloopt vandaag"
        else -> plural(days.toLong(), "Nog 1 dag", "Nog $days dagen")
    }
    override val markSeen = "Gezien"

    override fun money(minor: Long, currency: String) = formatMoney(minor, currency, decimalComma = true)
}

object PtBrTabs : TabTexts {
    override val tabHome = "Início"
    override val tabOrders = "Pedidos"
    override val tabProducts = "Produtos"
    override val tabExpiring = "Validade"

    override val add = "Adicionar"
    override val takePhotoHint = "Digitalize páginas com a câmera e envie para Recebidos"
    override val uploadFileHint = "Envie um PDF ou uma imagem deste celular para Recebidos"
    override val account = "Conta"
    override val expiringTabSwitch = "Aba Validade"

    override val back = "Voltar"
    override val retry = "Tentar de novo"
    override val cancel = "Cancelar"
    override val save = "Salvar"
    override val confirmTitle = "Salvar esta alteração?"
    override val saveFailed = "Não foi possível salvar. Verifique a conexão e tente de novo."
    override val loadFailed = "Não foi possível carregar. Verifique a conexão e tente de novo."
    override val loadMore = "Mostrar mais"
    override val changeSaved = "Salvo."

    override val all = "Todos"
    override val searchOrders = "Buscar número do pedido ou cliente"
    override val noOrders = "Nenhum pedido para separar."
    override fun orderCount(count: Long) = plural(count, "1 pedido", "$count pedidos")
    override val beingPicked = "Em separação"
    override val beingPacked = "Em embalagem"
    override fun shipBy(date: String) = "Enviar até $date"
    override fun delivery(day: String, slot: String?) = "Entrega $day" + (slot?.let { ", $it" } ?: "")
    override val items = "Itens"
    override val stockPending = "Estoque ainda não baixado"
    override val notLinked = "Não vinculado a um produto"
    override val note = "Observação do cliente"

    override val searchProducts = "Buscar produtos"
    override val scanBarcode = "Ler código de barras"
    override val barcodeHint = "Aponte a câmera para o código de barras do produto."
    override val noProducts = "Nenhum produto encontrado."
    override fun notFound(code: String) = "Nenhum produto tem o código de barras $code."
    override val price = "Preço"
    override val salePrice = "Preço promocional"
    override val saleEnds = "Promoção termina"
    override fun saleUntil(date: String) = "até $date"
    override val stock = "Estoque"
    override val generalStock = "Estoque geral"
    override fun lot(lot: String) = if (lot.isBlank()) "Lote sem número" else "Lote $lot"
    override fun expires(date: String) = "Vence em $date"
    override val noExpiry = "Sem data de validade"
    override val noStockAccess = "Não foi possível carregar o estoque."
    override fun unit(unitType: String) = if (unitType == "kilo") "g" else ""
    override val changePrice = "Alterar preço"
    override val recount = "Contar"
    override val recountHint = "Conte o que há; a diferença é lançada."
    override val newBatch = "Novo lote"
    override val lotNumber = "Número do lote"
    override val expiryDate = "Data de validade"
    override val pickDate = "Escolher data"
    override val clearDate = "Sem data"
    override val quantity = "Quantidade"
    override val countedQuantity = "Quantidade contada"
    override val warehouse = "Depósito"
    override fun confirmPrice(price: String, sale: String?) = "Novo preço $price" + (sale?.let { ", preço promocional $it" } ?: ", sem preço promocional") + "."
    override val clearSearch = "Limpar busca"
    override val noOrdersHint = "Novos pedidos aparecem aqui assim que chegam."
    override fun itemCount(count: Long) = plural(count, "1 item", "$count itens")
    override val noProductsHint = "Tente menos letras ou leia o código de barras."
    override fun totalStock(total: Long, unit: String) = "Total $total$unit"
    override val noStock = "Sem estoque"
    override val stockHint = "Toque numa linha para adicionar, baixar ou contar."
    override val addHint = "Mercadoria recebida neste estoque."
    override val remove = "Baixar"
    override val removeHint = "Mercadoria danificada, perdida ou vencida que sai."
    override fun removeReason(reason: RemoveReason) = when (reason) {
        RemoveReason.Damaged -> "Danificado"
        RemoveReason.Expired -> "Vencido"
        RemoveReason.Lost -> "Perdido"
    }
    override fun inStock(quantity: Long, unit: String) = "$quantity$unit em estoque"
    override fun afterChange(from: Long, to: Long, unit: String) = "$from$unit → $to$unit"
    override fun addAmount(quantity: Long, unit: String) = "Adicionar $quantity$unit"
    override fun removeAmount(quantity: Long, unit: String) = "Baixar $quantity$unit"
    override val saveCount = "Salvar contagem"
    override val less = "Um a menos"
    override val more = "Um a mais"
    override val newBatchHint = "Mercadoria recebida com lote e validade próprios."
    override fun priceProblem(problem: PriceProblem) = when (problem) {
        PriceProblem.Missing -> "Informe um preço, como 4,99."
        PriceProblem.SaleAbovePrice -> "O preço promocional não pode ser maior que o preço."
        PriceProblem.SaleEndWithoutSale -> "O fim da promoção precisa de um preço promocional."
    }
    override fun stockProblem(problem: StockProblem) = when (problem) {
        StockProblem.NoWarehouse -> "Escolha um depósito."
        StockProblem.Quantity -> "Informe um número inteiro."
        StockProblem.Expiry -> "Informe a validade como AAAA-MM-DD."
        StockProblem.TooMany -> "É mais do que há."
    }

    override val createPromotion = "Criar promoção"
    override val promotionName = "Nome"
    override fun discountType(type: DiscountType) = when (type) {
        DiscountType.Percentage -> "Desconto em %"
        DiscountType.FixedAmount -> "Valor de desconto"
        DiscountType.FixedPrice -> "Preço fixo"
    }
    override fun discountValue(type: DiscountType) = when (type) {
        DiscountType.Percentage -> "Percentual"
        DiscountType.FixedAmount -> "Valor de desconto"
        DiscountType.FixedPrice -> "Preço"
    }
    override val startsOn = "Início"
    override val endsOn = "Fim"
    override val activeNow = "Ativa"
    override val activeNowHint = "Desligada, fica salva como rascunho."
    override fun confirmPromotion(name: String, value: String, from: String, to: String?) =
        "$name: $value, de $from" + (to?.let { " até $it" } ?: ", sem fim") + "."
    override fun promotionProblem(problem: PromotionProblem) = when (problem) {
        PromotionProblem.Name -> "Dê um nome à promoção."
        PromotionProblem.Value -> "Informe um desconto acima de 0 (no máximo 100 %)."
        PromotionProblem.Dates -> "O fim não pode ser antes do início."
    }
    override val promotionCreated = "Promoção criada."

    override val nothingExpires = "Nada vence em breve."
    override fun window(days: Int, open: Int) = "$days dias ($open)"
    override fun daysLeft(days: Int) = when {
        days < 0 -> "Vencido"
        days == 0 -> "Vence hoje"
        else -> plural(days.toLong(), "Falta 1 dia", "Faltam $days dias")
    }
    override val markSeen = "Marcar como visto"

    override fun money(minor: Long, currency: String) = formatMoney(minor, currency, decimalComma = true)
}
