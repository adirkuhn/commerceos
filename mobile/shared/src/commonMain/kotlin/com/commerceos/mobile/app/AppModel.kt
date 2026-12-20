package com.commerceos.mobile.app

import com.commerceos.mobile.AppInfo
import com.commerceos.mobile.api.ApiException
import com.commerceos.mobile.api.CommerceApi
import com.commerceos.mobile.api.IncomingKind
import com.commerceos.mobile.api.MobileConfig
import com.commerceos.mobile.api.ModuleState
import com.commerceos.mobile.api.NotCommerceOS
import com.commerceos.mobile.api.PublicApi
import com.commerceos.mobile.api.QueueCounts
import com.commerceos.mobile.api.SignedOut
import com.commerceos.mobile.api.TodayQueue
import com.commerceos.mobile.api.Upload
import com.commerceos.mobile.auth.Authenticator
import com.commerceos.mobile.auth.Credentials
import com.commerceos.mobile.auth.Device
import com.commerceos.mobile.auth.Pkce
import com.commerceos.mobile.auth.loginPageUrl
import com.commerceos.mobile.connect.AuthRedirect
import com.commerceos.mobile.connect.ServerAddress
import com.commerceos.mobile.home.READ_ONLY_ROLE
import com.commerceos.mobile.home.Abilities
import com.commerceos.mobile.home.abilitiesOf
import com.commerceos.mobile.expiring.ExpiringModel
import com.commerceos.mobile.orders.OrdersModel
import com.commerceos.mobile.platform.MemorySecretStore
import com.commerceos.mobile.products.ProductsModel
import com.commerceos.mobile.settings.LocalSettings
import com.commerceos.mobile.home.isAtLeast
import com.commerceos.mobile.home.roleOf
import com.commerceos.mobile.outbox.Delivery
import com.commerceos.mobile.outbox.Outbox
import io.ktor.client.HttpClient
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlin.coroutines.cancellation.CancellationException

enum class Problem { NotAnAddress, NotAppCode, NotCommerceOS, Unreachable, UpdateApp, LoginFailed, LoginCancelled, Revoked }

/** Where the user is: connecting to a server, signing in, or in the app. */
sealed interface Screen {
    data object Starting : Screen
    data class Connect(val input: String = "", val problem: Problem? = null, val busy: Boolean = false, val minVersion: String = "") : Screen
    data class Login(val server: ServerAddress, val config: MobileConfig, val problem: Problem? = null, val busy: Boolean = false) : Screen
    data class Home(val server: ServerAddress, val device: Device) : Screen
}

/** What the home screen shows. Null figures are not loaded (yet). */
data class HomeState(
    val loading: Boolean = false,
    val failed: Boolean = false,
    val today: TodayQueue? = null,
    val pack: QueueCounts? = null,
    val abilities: Abilities = Abilities(),
    val waiting: Int = 0,
) {
    val canUpload: Boolean get() = abilities.upload
}

/** A one-off message for the user. */
sealed interface Notice {
    data object Saved : Notice
    data class Refused(val count: Int) : Notice
}

/**
 * The app's state and what the screens can do: connect, sign in through the
 * browser, see the shop's day and send documents to Incoming.
 */
class AppModel(
    private val credentials: Credentials,
    private val http: HttpClient,
    private val outbox: Outbox,
    private val scope: CoroutineScope,
    private val deviceName: String,
    private val appVersion: String = AppInfo.VERSION,
    private val settings: LocalSettings = LocalSettings(MemorySecretStore()),
) {
    private val publicApi = PublicApi(http)
    private val auth = Authenticator(publicApi, credentials)

    /** The API as the signed-in device; a revoked device signs the app out. */
    private val session = object : Session {
        override suspend fun <T> call(block: suspend (CommerceApi) -> T): T {
            val home = _screen.value as? Screen.Home ?: throw SignedOut()
            try {
                return block(CommerceApi(http, home.server, auth))
            } catch (e: SignedOut) {
                if (_screen.value is Screen.Home) forget(home.server, Problem.Revoked)
                throw e
            }
        }
    }

    /** The tabs' own models. */
    val orders = OrdersModel(session, scope)
    val products = ProductsModel(session, scope)
    val expiring = ExpiringModel(session, scope)

    private val _expiringTab = MutableStateFlow(true)

    /** This phone's switch for the Expiring tab. */
    val expiringTab: StateFlow<Boolean> = _expiringTab.asStateFlow()

    /** Starts sending the outbox in the background; set by the platform (WorkManager on Android). */
    var scheduleUpload: () -> Unit = {}

    private val _screen = MutableStateFlow<Screen>(Screen.Starting)
    val screen: StateFlow<Screen> = _screen.asStateFlow()

    private val _home = MutableStateFlow(HomeState())
    val home: StateFlow<HomeState> = _home.asStateFlow()

    private val _notices = MutableSharedFlow<Notice>(extraBufferCapacity = 4)
    val notices: SharedFlow<Notice> = _notices.asSharedFlow()

    /** Loading what was saved; a link opened at launch waits for it. */
    private val started: Job = scope.launch { start() }

    private suspend fun start() {
        _expiringTab.value = settings.expiringTab()
        val server = credentials.server()
        val device = credentials.device()
        when {
            server != null && device != null -> {
                _screen.value = Screen.Home(server, device)
                refresh()
                scheduleUpload()
            }
            server != null -> toLogin(server, problem = null)
            else -> _screen.value = Screen.Connect()
        }
    }

    /** Connects to the address typed in or read from a QR code. */
    fun connect(input: String) = scope.launch {
        started.join()
        if (_screen.value is Screen.Home) return@launch
        val server = ServerAddress.parse(input)
        if (server == null) {
            _screen.value = Screen.Connect(input, Problem.NotAnAddress)
            return@launch
        }
        _screen.value = Screen.Connect(input, busy = true)
        val config = when (val r = loadConfig(server)) {
            is Loaded.Ok -> r.config
            is Loaded.Failed -> {
                _screen.value = Screen.Connect(input, r.problem, minVersion = r.minVersion)
                return@launch
            }
        }
        credentials.saveServer(server)
        _screen.value = Screen.Login(server, config)
    }

    /** Connects to the server in a scanned QR code; a code that is not the app's says so without asking any server. */
    fun scanned(text: String) {
        if (ServerAddress.scanned(text) != null) {
            connect(text.trim())
        } else {
            scope.launch {
                started.join()
                if (_screen.value is Screen.Connect) _screen.value = Screen.Connect(problem = Problem.NotAppCode)
            }
        }
    }

    /** Back to the connect screen, from the login screen. */
    fun changeServer() {
        val current = (_screen.value as? Screen.Login)?.server?.url.orEmpty()
        _screen.value = Screen.Connect(current)
    }

    /**
     * Starts a browser login and gives the address to open. The verifier is
     * saved first, so the login can finish even if the phone stopped the
     * app while the browser was open.
     */
    suspend fun startSignIn(): String? {
        val login = _screen.value as? Screen.Login ?: return null
        val pkce = Pkce.create()
        credentials.savePendingVerifier(pkce.verifier)
        _screen.value = login.copy(problem = null)
        // The server takes 1 to 100 characters.
        val name = deviceName.trim().take(100).ifBlank { "Phone" }
        return loginPageUrl(login.config.loginUrl, pkce.challenge, name)
    }

    /** A commerceos:// link: a browser login coming back, or a server's connect link. */
    fun open(link: String) {
        when (val redirect = AuthRedirect.parse(link)) {
            is AuthRedirect.Code -> scope.launch { finishSignIn(redirect.code) }
            AuthRedirect.Cancelled -> scope.launch { failSignIn(Problem.LoginCancelled) }
            AuthRedirect.Failed -> scope.launch { failSignIn(Problem.LoginFailed) }
            null -> if (ServerAddress.parse(link) != null) connect(link)
        }
    }

    /** The browser came back without a code: the user cancelled, or the page sent an error. */
    private suspend fun failSignIn(problem: Problem) {
        started.join()
        credentials.savePendingVerifier(null)
        val login = _screen.value as? Screen.Login ?: return
        _screen.value = login.copy(problem = problem, busy = false)
    }

    private suspend fun finishSignIn(code: String) {
        started.join()
        val server = credentials.server() ?: return
        val verifier = credentials.pendingVerifier() ?: return
        val login = _screen.value as? Screen.Login
        login?.let { _screen.value = it.copy(busy = true, problem = null) }
        try {
            val grant = publicApi.exchange(server, code, verifier)
            val device = Device(grant.deviceId, grant.deviceToken, grant.user.name, grant.tenant.name)
            credentials.saveDevice(device)
            credentials.savePendingVerifier(null)
            auth.use(grant.accessToken)
            _home.value = HomeState()
            _screen.value = Screen.Home(server, device)
            refresh()
            scheduleUpload()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            credentials.savePendingVerifier(null)
            val config = login?.config ?: (loadConfig(server) as? Loaded.Ok)?.config
            _screen.value = if (config != null) Screen.Login(server, config, Problem.LoginFailed) else Screen.Connect(server.url, Problem.Unreachable)
        }
    }

    /** Signs out: the device is revoked on the server when it can be reached, and forgotten here. */
    fun signOut() = scope.launch {
        val home = _screen.value as? Screen.Home ?: return@launch
        withTimeoutOrNull(5_000) {
            runCatching { CommerceApi(http, home.server, auth).revoke(home.device.id) }
        }
        forget(home.server, problem = null)
    }

    /** Loads the home screen's figures again. */
    fun reload() = scope.launch { refresh() }

    private suspend fun refresh() {
        val home = _screen.value as? Screen.Home ?: return
        val api = CommerceApi(http, home.server, auth)
        _home.update { it.copy(loading = true, failed = false) }
        try {
            // The token first: on start this is the refresh through the device token.
            val role = roleOf(auth.token())
            _home.value = coroutineScope {
                val today = async { api.today() }
                val pack = async { optional { api.packingCounts() } }
                val modules = async { optional { api.modules() } }
                val permissions = async { if (role == READ_ONLY_ROLE) optional { api.myPermissions() } else null }
                HomeState(
                    today = today.await(),
                    pack = pack.await(),
                    abilities = abilitiesOf(role, permissions.await(), modules.await()),
                    waiting = outbox.pendingCount(),
                )
            }
            if (_expiringTab.value) expiring.refresh()
        } catch (e: CancellationException) {
            throw e
        } catch (_: SignedOut) {
            forget(home.server, Problem.Revoked)
        } catch (_: Exception) {
            _home.update { it.copy(loading = false, failed = true) }
        }
    }

    /** A figure the user's role may not read: left out rather than failing the screen. */
    private suspend fun <T> optional(block: suspend () -> T): T? = try {
        block()
    } catch (e: ApiException) {
        if (e.status == 403 || e.status == 404) null else throw e
    }

    /** Turns the Expiring tab on or off on this phone. */
    fun setExpiringTab(on: Boolean) = scope.launch {
        settings.setExpiringTab(on)
        _expiringTab.value = on
        if (on) expiring.refresh()
    }

    /**
     * Saves the files on the phone; they go to Incoming in the background.
     * Sent as a purchase invoice, as email-in sends them: reading the
     * document proposes its real kind (receipt, credit note) on the server.
     */
    fun queue(files: List<Upload>) = scope.launch {
        if (files.isEmpty()) return@launch
        outbox.add(IncomingKind.PurchaseInvoice, files)
        _home.update { it.copy(waiting = outbox.pendingCount()) }
        _notices.emit(Notice.Saved)
        scheduleUpload()
    }

    /** Sends what waits in the outbox; the platform's background job calls this. */
    suspend fun deliver(): Delivery {
        started.join()
        val server = credentials.server() ?: return Delivery.SignedOut
        if (credentials.device() == null) return Delivery.SignedOut
        val api = CommerceApi(http, server, auth)
        val result = outbox.send { kind, files -> api.upload(kind, files) }
        _home.update { it.copy(waiting = outbox.pendingCount()) }
        when (result) {
            is Delivery.Done -> if (result.refused > 0) _notices.emit(Notice.Refused(result.refused))
            Delivery.SignedOut -> (_screen.value as? Screen.Home)?.let { forget(it.server, Problem.Revoked) }
            Delivery.Retry -> Unit
        }
        return result
    }

    private suspend fun forget(server: ServerAddress, problem: Problem?) {
        credentials.saveDevice(null)
        auth.use(null)
        _home.value = HomeState()
        orders.reset()
        products.reset()
        expiring.forget()
        toLogin(server, problem)
    }

    private suspend fun toLogin(server: ServerAddress, problem: Problem?) {
        _screen.value = when (val r = loadConfig(server)) {
            is Loaded.Ok -> Screen.Login(server, r.config, problem)
            is Loaded.Failed -> Screen.Connect(server.url, r.problem, minVersion = r.minVersion)
        }
    }

    private sealed interface Loaded {
        data class Ok(val config: MobileConfig) : Loaded
        data class Failed(val problem: Problem, val minVersion: String = "") : Loaded
    }

    private suspend fun loadConfig(server: ServerAddress): Loaded = try {
        val config = publicApi.config(server)
        if (isAtLeast(appVersion, config.minAppVersion)) Loaded.Ok(config) else Loaded.Failed(Problem.UpdateApp, config.minAppVersion)
    } catch (e: CancellationException) {
        throw e
    } catch (_: NotCommerceOS) {
        Loaded.Failed(Problem.NotCommerceOS)
    } catch (e: ApiException) {
        Loaded.Failed(if (e.status >= 500) Problem.Unreachable else Problem.NotCommerceOS)
    } catch (_: Exception) {
        Loaded.Failed(Problem.Unreachable)
    }
}
