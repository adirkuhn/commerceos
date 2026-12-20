package com.commerceos.mobile.i18n

import com.commerceos.mobile.home.Attention

/** Every text the app shows, in the phone's language: English, Dutch or Brazilian Portuguese. */
interface Texts : TabTexts {
    val connectTitle: String
    val connectIntro: String
    val connectAddress: String
    val connectContinue: String
    val connectScan: String
    val connectNotAnAddress: String
    val connectNotAppCode: String
    val connectNotCommerceOS: String
    val connectUnreachable: String
    fun connectUpdateApp(version: String): String
    val notEncrypted: String

    val scanTitle: String
    val scanHint: String
    val scanNoCamera: String
    val scanAllow: String
    val close: String

    val loginTitle: String
    fun loginIntro(shop: String): String
    val loginSignIn: String
    val loginChangeServer: String
    val loginFailed: String
    val loginCancelled: String
    val loginRevoked: String

    val refresh: String
    val refreshFailed: String
    val signOut: String
    val pack: String
    fun toPack(count: Long): String
    val regular: String
    val frozen: String
    fun toPick(count: Long): String
    fun toShip(count: Long): String
    val needsAttention: String
    val allClear: String
    fun attention(kind: Attention, count: Long): String

    val incoming: String
    val incomingIntro: String
    val takePhoto: String
    val uploadFile: String
    val kindInvoice: String
    val kindReceipt: String
    val saved: String
    fun waiting(count: Int): String
    fun refused(count: Int): String
    val scannerUnavailable: String
}

/** The texts for a BCP 47 language tag such as nl-BE or pt-BR; English for any other language. */
fun textsFor(languageTag: String): Texts {
    val lang = languageTag.substringBefore('-').substringBefore('_').lowercase()
    return when (lang) {
        "nl" -> Nl
        "pt" -> PtBr
        else -> En
    }
}

private fun plural(count: Long, one: String, other: String) = if (count == 1L) one else other

object En : Texts, TabTexts by EnTabs {
    override val connectTitle = "Connect to CommerceOS"
    override val connectIntro = "Scan the QR code under Settings › Account › Mobile app in CommerceOS, or type in the address of your server."
    override val connectAddress = "Server address"
    override val connectContinue = "Continue"
    override val connectScan = "Scan QR code"
    override val connectNotAnAddress = "This is not a server address."
    override val connectNotAppCode = "This isn't a CommerceOS app code. In CommerceOS, open Settings › Account › Mobile app, or the top bar's Connect a phone or scanner button, CommerceOS app tab."
    override val connectNotCommerceOS = "No CommerceOS found at this address."
    override val connectUnreachable = "The server could not be reached. Check the address and your connection."
    override fun connectUpdateApp(version: String) = "This server needs version $version of the app or newer. Update the app first."
    override val notEncrypted = "This connection is not encrypted. Only use it on a network you trust."

    override val scanTitle = "Scan the QR code"
    override val scanHint = "Point the camera at the QR code under Settings › Account › Mobile app in CommerceOS."
    override val scanNoCamera = "Allow the camera to scan the QR code, or type in the address."
    override val scanAllow = "Allow camera"
    override val close = "Close"

    override val loginTitle = "Sign in"
    override fun loginIntro(shop: String) = "Sign in to $shop in your browser. This phone then stays signed in until you sign out or remove it under Settings › Account › Mobile app."
    override val loginSignIn = "Sign in"
    override val loginChangeServer = "Change server"
    override val loginFailed = "Signing in did not work. Try again."
    override val loginCancelled = "Sign-in cancelled."
    override val loginRevoked = "This phone was signed out. Sign in again."

    override val refresh = "Refresh"
    override val refreshFailed = "Could not load the latest figures. Pull down to try again."
    override val signOut = "Sign out"
    override val pack = "Pack"
    override fun toPack(count: Long) = plural(count, "order to pack", "orders to pack")
    override val regular = "Regular"
    override val frozen = "Frozen"
    override fun toPick(count: Long) = plural(count, "order to pick", "orders to pick")
    override fun toShip(count: Long) = plural(count, "order to ship today", "orders to ship today")
    override val needsAttention = "Needs attention"
    override val allClear = "Nothing needs attention."
    override fun attention(kind: Attention, count: Long) = when (kind) {
        Attention.ExpiredBatches -> plural(count, "$count expired batch to write off", "$count expired batches to write off")
        Attention.StockIssues -> plural(count, "$count order waiting on stock", "$count orders waiting on stock")
        Attention.ExpiringBatches -> plural(count, "$count batch expires within 7 days", "$count batches expire within 7 days")
        Attention.UnmatchedSkus -> plural(count, "$count order with unmatched SKUs", "$count orders with unmatched SKUs")
    }

    override val incoming = "Incoming"
    override val incomingIntro = "Send a supplier's invoice or a receipt to Incoming."
    override val takePhoto = "Take photo"
    override val uploadFile = "Upload file"
    override val kindInvoice = "Invoice"
    override val kindReceipt = "Receipt"
    override val saved = "Saved. It goes to Incoming as soon as the server can be reached."
    override fun waiting(count: Int) = plural(count.toLong(), "1 document waiting to be sent", "$count documents waiting to be sent")
    override fun refused(count: Int) = plural(count.toLong(), "The server refused 1 document.", "The server refused $count documents.")
    override val scannerUnavailable = "The document scanner is not available on this phone. Use Upload file instead."
}

object Nl : Texts, TabTexts by NlTabs {
    override val connectTitle = "Verbinden met CommerceOS"
    override val connectIntro = "Scan de QR-code onder Instellingen › Account › Mobiele app in CommerceOS, of typ het adres van je server."
    override val connectAddress = "Serveradres"
    override val connectContinue = "Verder"
    override val connectScan = "QR-code scannen"
    override val connectNotAnAddress = "Dit is geen serveradres."
    override val connectNotAppCode = "Dit is geen code voor de CommerceOS-app. Open in CommerceOS Instellingen › Account › Mobiele app, of in de bovenbalk de knop Telefoon of scanner koppelen, tabblad CommerceOS-app."
    override val connectNotCommerceOS = "Op dit adres is geen CommerceOS gevonden."
    override val connectUnreachable = "De server is niet bereikbaar. Controleer het adres en je verbinding."
    override fun connectUpdateApp(version: String) = "Deze server vraagt versie $version van de app of nieuwer. Werk de app eerst bij."
    override val notEncrypted = "Deze verbinding is niet versleuteld. Gebruik haar alleen op een netwerk dat je vertrouwt."

    override val scanTitle = "Scan de QR-code"
    override val scanHint = "Richt de camera op de QR-code onder Instellingen › Account › Mobiele app in CommerceOS."
    override val scanNoCamera = "Geef toegang tot de camera om de QR-code te scannen, of typ het adres."
    override val scanAllow = "Camera toestaan"
    override val close = "Sluiten"

    override val loginTitle = "Inloggen"
    override fun loginIntro(shop: String) = "Log in bij $shop in je browser. Deze telefoon blijft daarna ingelogd tot je uitlogt of hem verwijdert onder Instellingen › Account › Mobiele app."
    override val loginSignIn = "Inloggen"
    override val loginChangeServer = "Andere server"
    override val loginFailed = "Inloggen is niet gelukt. Probeer het opnieuw."
    override val loginCancelled = "Inloggen geannuleerd."
    override val loginRevoked = "Deze telefoon is uitgelogd. Log opnieuw in."

    override val refresh = "Vernieuwen"
    override val refreshFailed = "De laatste cijfers konden niet worden geladen. Trek omlaag om het opnieuw te proberen."
    override val signOut = "Uitloggen"
    override val pack = "Inpakken"
    override fun toPack(count: Long) = plural(count, "bestelling in te pakken", "bestellingen in te pakken")
    override val regular = "Gewoon"
    override val frozen = "Diepvries"
    override fun toPick(count: Long) = plural(count, "bestelling te picken", "bestellingen te picken")
    override fun toShip(count: Long) = plural(count, "bestelling vandaag te verzenden", "bestellingen vandaag te verzenden")
    override val needsAttention = "Vraagt aandacht"
    override val allClear = "Niets vraagt aandacht."
    override fun attention(kind: Attention, count: Long) = when (kind) {
        Attention.ExpiredBatches -> plural(count, "$count verlopen partij af te boeken", "$count verlopen partijen af te boeken")
        Attention.StockIssues -> plural(count, "$count bestelling wacht op voorraad", "$count bestellingen wachten op voorraad")
        Attention.ExpiringBatches -> plural(count, "$count partij verloopt binnen 7 dagen", "$count partijen verlopen binnen 7 dagen")
        Attention.UnmatchedSkus -> plural(count, "$count bestelling met onbekende SKUs", "$count bestellingen met onbekende SKUs")
    }

    override val incoming = "Inkomend"
    override val incomingIntro = "Stuur een factuur van een leverancier of een bonnetje naar Inkomend."
    override val takePhoto = "Foto maken"
    override val uploadFile = "Bestand uploaden"
    override val kindInvoice = "Factuur"
    override val kindReceipt = "Bonnetje"
    override val saved = "Bewaard. Het gaat naar Inkomend zodra de server bereikbaar is."
    override fun waiting(count: Int) = plural(count.toLong(), "1 document wacht om verstuurd te worden", "$count documenten wachten om verstuurd te worden")
    override fun refused(count: Int) = plural(count.toLong(), "De server heeft 1 document geweigerd.", "De server heeft $count documenten geweigerd.")
    override val scannerUnavailable = "De documentscanner is niet beschikbaar op deze telefoon. Gebruik Bestand uploaden."
}

/** Brazilian Portuguese: 0 and 1 take the singular. */
object PtBr : Texts, TabTexts by PtBrTabs {
    private fun pt(count: Long, one: String, other: String) = if (count == 0L || count == 1L) one else other

    override val connectTitle = "Conectar ao CommerceOS"
    override val connectIntro = "Escaneie o QR code em Configurações › Conta › App de celular no CommerceOS, ou digite o endereço do seu servidor."
    override val connectAddress = "Endereço do servidor"
    override val connectContinue = "Continuar"
    override val connectScan = "Escanear QR code"
    override val connectNotAnAddress = "Isto não é um endereço de servidor."
    override val connectNotAppCode = "Este não é um código do app CommerceOS. No CommerceOS, abra Configurações › Conta › App de celular, ou o botão Conectar celular ou leitor na barra superior, aba App CommerceOS."
    override val connectNotCommerceOS = "Nenhum CommerceOS encontrado neste endereço."
    override val connectUnreachable = "Não foi possível acessar o servidor. Verifique o endereço e a sua conexão."
    override fun connectUpdateApp(version: String) = "Este servidor precisa da versão $version do app ou mais nova. Atualize o app primeiro."
    override val notEncrypted = "Esta conexão não é criptografada. Use-a somente em uma rede de confiança."

    override val scanTitle = "Escaneie o QR code"
    override val scanHint = "Aponte a câmera para o QR code em Configurações › Conta › App de celular no CommerceOS."
    override val scanNoCamera = "Permita o uso da câmera para escanear o QR code, ou digite o endereço."
    override val scanAllow = "Permitir câmera"
    override val close = "Fechar"

    override val loginTitle = "Entrar"
    override fun loginIntro(shop: String) = "Entre em $shop no navegador. Este celular continua conectado até você sair ou removê-lo em Configurações › Conta › App de celular."
    override val loginSignIn = "Entrar"
    override val loginChangeServer = "Trocar de servidor"
    override val loginFailed = "Não foi possível entrar. Tente novamente."
    override val loginCancelled = "Login cancelado."
    override val loginRevoked = "Este celular foi desconectado. Entre novamente."

    override val refresh = "Atualizar"
    override val refreshFailed = "Não foi possível carregar os números mais recentes. Puxe para baixo para tentar de novo."
    override val signOut = "Sair"
    override val pack = "Embalar"
    override fun toPack(count: Long) = pt(count, "pedido para embalar", "pedidos para embalar")
    override val regular = "Normal"
    override val frozen = "Congelado"
    override fun toPick(count: Long) = pt(count, "pedido para separar", "pedidos para separar")
    override fun toShip(count: Long) = pt(count, "pedido para enviar hoje", "pedidos para enviar hoje")
    override val needsAttention = "Precisa de atenção"
    override val allClear = "Nada precisa de atenção."
    override fun attention(kind: Attention, count: Long) = when (kind) {
        Attention.ExpiredBatches -> pt(count, "$count lote vencido para baixar", "$count lotes vencidos para baixar")
        Attention.StockIssues -> pt(count, "$count pedido aguardando estoque", "$count pedidos aguardando estoque")
        Attention.ExpiringBatches -> pt(count, "$count lote vence em até 7 dias", "$count lotes vencem em até 7 dias")
        Attention.UnmatchedSkus -> pt(count, "$count pedido com SKUs não vinculados", "$count pedidos com SKUs não vinculados")
    }

    override val incoming = "Recebidos"
    override val incomingIntro = "Envie uma fatura de fornecedor ou um recibo para Recebidos."
    override val takePhoto = "Tirar foto"
    override val uploadFile = "Enviar arquivo"
    override val kindInvoice = "Fatura"
    override val kindReceipt = "Recibo"
    override val saved = "Salvo. Vai para Recebidos assim que o servidor estiver acessível."
    override fun waiting(count: Int) = pt(count.toLong(), "$count documento aguardando envio", "$count documentos aguardando envio")
    override fun refused(count: Int) = pt(count.toLong(), "O servidor recusou $count documento.", "O servidor recusou $count documentos.")
    override val scannerUnavailable = "O scanner de documentos não está disponível neste celular. Use Enviar arquivo."
}
