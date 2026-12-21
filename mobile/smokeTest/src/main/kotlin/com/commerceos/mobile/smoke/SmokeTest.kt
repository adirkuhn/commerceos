package com.commerceos.mobile.smoke

import android.content.Intent
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import androidx.test.uiautomator.StaleObjectException
import androidx.test.uiautomator.UiDevice
import androidx.test.uiautomator.UiObject2
import androidx.test.uiautomator.Until
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import java.net.InetAddress

/**
 * The minified app, driven as a user would: Connect, the QR scanner (the
 * camera starts), typing a server address, the browser login, then every
 * tab: Home, the + sheet (Incoming), Orders and one order with its batches,
 * Products (a fuzzy search, a product, its stock rows' sheets, adding
 * stock, the barcode camera), Expiring, and its switch in the account
 * menu. The stock sheets are shot again at a 1.3 font scale, all on a
 * 360 dp wide screen. Any crash on the phone fails it.
 */
@RunWith(AndroidJUnit4::class)
class SmokeTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val device = UiDevice.getInstance(instrumentation)
    private val server = MockWebServer()
    private val fake = FakeCommerceOS { base }
    private val base get() = "http://127.0.0.1:${server.port}"

    @Before
    fun setUp() {
        server.dispatcher = fake
        server.start(InetAddress.getByName("127.0.0.1"), 0)
        shell("pm clear $APP")
        shell("pm grant $APP android.permission.CAMERA")
        shell("logcat -b crash -c")
        shell("rm -rf $SHOTS")
        // A fresh emulator may show "System UI isn't responding" over the app;
        // crashes are still caught from the crash log.
        shell("settings put global hide_error_dialogs 1")
        // A 360 dp wide screen (the small phones the layout must fit) at the normal font size.
        shell("wm density $DENSITY_360DP")
        shell("settings put system font_scale 1.0")
    }

    @After
    fun tearDown() {
        server.shutdown()
        shell("settings put system font_scale 1.0")
        shell("wm density reset")
    }

    @Test
    fun connectSignInAndVisitEveryTab() {
        launch()

        // Connect → the QR scanner: the camera starts, then close it.
        find(By.text("Scan QR code")).click()
        find(By.desc("Close"))
        // The camera and the frame analysis get going.
        Thread.sleep(CAMERA_MS)
        assertNoCrash()
        find(By.desc("Close")).click()

        // Type the address of the fake server.
        type(By.clazz("android.widget.EditText"), base)
        find(By.text("Continue")).click()

        // The login screen, then the browser login.
        find(By.text("Change server"))
        assertTrue("the app read /mobile/config", "/api/v1/mobile/config" in fake.requests)

        // Cancel on the login page hands back to the app, which says so.
        device.findObjects(By.text("Sign in")).last().click()
        device.wait(Until.gone(By.pkg(APP).depth(0)), WAIT_MS)
        shell("am start -W -a android.intent.action.VIEW -d commerceos://auth?error=cancelled $APP")
        find(By.text("Sign-in cancelled."))
        assertEquals(APP, device.currentPackageName)
        assertFalse("a cancel trades no code", "/api/v1/iam/devices/token" in fake.requests)

        // Then sign in for real.
        device.findObjects(By.text("Sign in")).last().click()
        device.wait(Until.gone(By.pkg(APP).depth(0)), WAIT_MS)
        assertNotEquals("a browser opened the login page", APP, device.currentPackageName)
        // The login page sends the browser back with a code: as the server would.
        shell("am start -W -a android.intent.action.VIEW -d commerceos://auth?code=smoke-code $APP")

        // Home with the fake shop's figures.
        find(By.text(FakeCommerceOS.SHOP))
        find(By.text(FakeCommerceOS.USER))
        find(By.text("orders to pack"))
        assertTrue("the code was traded for a device", "/api/v1/iam/devices/token" in fake.requests)

        screenshot("1-home")

        // The + button: its sheet sends a photo or a file to Incoming. Open the file picker and come back.
        find(By.desc("Add")).click()
        find(By.text("Take photo"))
        assertFalse("no kind to choose: the server reads it", device.hasObject(By.text("Receipt")))
        screenshot("2-add-sheet")
        find(By.text("Upload file")).click()
        device.wait(Until.gone(By.pkg(APP).depth(0)), WAIT_MS)
        device.pressBack()
        find(By.text(FakeCommerceOS.SHOP))
        assertEquals(APP, device.currentPackageName)

        // Orders: the picking queue, then one order's items and the batches they came from.
        find(By.text("Orders")).click()
        find(By.text("Ann Example"))
        screenshot("3-orders")
        find(By.text("Ann Example")).click()
        find(By.text(FakeCommerceOS.SKU))
        find(By.text("3×"))
        find(By.textStartsWith("Lot L-1"))
        find(By.textStartsWith("Lot M-88"))
        screenshot("4-order")
        assertTrue("the app read the order", "/api/v1/sales-orders/order-1" in fake.requests)
        device.pressBack()
        find(By.text("Ann Example"))

        // Products: a fuzzy search, open the product: price and its stock rows.
        find(By.text("Products")).click()
        type(By.clazz("android.widget.EditText"), "gr app")
        waitFor("the search was asked") { fake.requests.any { it.startsWith("/api/v1/pms/products?") && "search=gr%20app" in it } }
        find(By.text("Granny Smith apples"))
        screenshot("5-product-search")
        find(By.text(FakeCommerceOS.PRODUCT)).click()
        find(By.text("General stock"))
        find(By.text("Lot L-1"))
        find(By.text("Total 20"))
        find(By.desc("Change price"))
        assertFalse("the name is in the top bar only", device.findObjects(By.text(FakeCommerceOS.PRODUCT)).size > 1)
        screenshot("6-product")

        // A stock row opens its sheet: Add, Remove, Recount.
        stockSheets(suffix = "")

        // Add 5 to the batch: one tap books it.
        find(By.text("Lot L-1")).click()
        find(By.text("Add")).click()
        repeat(5) { find(By.desc("One more")).click() }
        find(By.text("Add 5")).click()
        waitFor("the receipt was sent") { "/api/v1/inventory/skus/sku-1/receive" in fake.requests }
        find(By.text("Saved."))
        find(By.text("General stock"))

        // The same at a large font: nothing wraps or runs off a 360 dp screen.
        shell("settings put system font_scale 1.3")
        Thread.sleep(SETTLE_MS)
        find(By.text("Lot L-1"))
        screenshot("6-product-1.3")
        stockSheets(suffix = "-1.3")
        shell("settings put system font_scale 1.0")
        Thread.sleep(SETTLE_MS)

        device.pressBack()
        find(By.text("Granny Smith apples"))

        // The barcode scanner: the camera starts, then close it.
        find(By.desc("Scan barcode")).click()
        find(By.desc("Close"))
        Thread.sleep(CAMERA_MS)
        assertNoCrash()
        find(By.desc("Close")).click()
        find(By.desc("Scan barcode"))

        // Expiring: the close-to-expiry list.
        find(By.text("Expiring")).click()
        find(By.text(FakeCommerceOS.EXPIRING))
        find(By.text("Mark as seen"))
        screenshot("9-expiring")

        // The account menu's switch turns the tab off on this phone, and on again.
        find(By.desc("Account")).click()
        find(By.text("Expiring tab")).click()
        device.pressBack()
        assertTrue("the Expiring tab is gone", device.wait(Until.gone(By.text("Expiring")), WAIT_MS))
        find(By.text("orders to pack"))
        screenshot("10-expiring-off")
        find(By.desc("Account")).click()
        find(By.text("Expiring tab")).click()
        device.pressBack()
        find(By.text("Expiring"))

        assertNoCrash()
    }

    /** A batch row's sheet, its Remove step, then the New batch form; screenshots named with [suffix]. */
    private fun stockSheets(suffix: String) {
        find(By.text("Lot L-1")).click()
        find(By.text("Remove"))
        find(By.text("Recount"))
        screenshot("7-stock-sheet$suffix")
        find(By.text("Remove")).click()
        find(By.text("Expired")).click()
        repeat(2) { find(By.desc("One more")).click() }
        find(By.text("Remove 2"))
        screenshot("7-stock-remove$suffix")
        device.pressBack()
        assertTrue("the sheet closed", device.wait(Until.gone(By.text("Remove 2")), WAIT_MS))
        find(By.text("New batch")).click()
        find(By.text("Lot number"))
        screenshot("8-new-batch$suffix")
        device.pressBack()
        assertTrue("the form closed", device.wait(Until.gone(By.text("Lot number")), WAIT_MS))
    }

    /** Waits until [check] holds. */
    private fun waitFor(what: String, check: () -> Boolean) {
        val until = System.currentTimeMillis() + WAIT_MS
        while (System.currentTimeMillis() < until) {
            if (check()) return
            Thread.sleep(200)
        }
        assertNoCrash()
        fail("timed out: $what")
    }

    /** A screenshot for the CI artifact (pulled from the emulator by android.yml). */
    private fun screenshot(name: String) {
        device.waitForIdle()
        shell("mkdir -p $SHOTS")
        shell("screencap -p $SHOTS/$name.png")
    }

    private fun launch() {
        val context = instrumentation.context
        val intent = context.packageManager.getLaunchIntentForPackage(APP) ?: error("$APP is not installed")
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)
        context.startActivity(intent)
        find(By.pkg(APP).depth(0))
    }

    /**
     * Types [text] into what the selector matches. Compose may redraw the
     * field between finding and typing (a list reloading under it), which
     * leaves the found object stale: find it again and retry.
     */
    private fun type(selector: BySelector, text: String) {
        repeat(5) { attempt ->
            try {
                find(selector).text = text
                return
            } catch (e: StaleObjectException) {
                if (attempt == 4) throw e
                Thread.sleep(300)
            }
        }
    }

    /** Waits for what the selector matches; a crash meanwhile fails with its stack trace. */
    private fun find(selector: BySelector): UiObject2 {
        val until = System.currentTimeMillis() + WAIT_MS
        while (System.currentTimeMillis() < until) {
            device.wait(Until.findObject(selector), 2_000)?.let { return it }
            // Another app's "isn't responding" dialog: wait for it.
            device.findObject(By.res("android:id/aerr_wait"))?.click()
        }
        assertNoCrash()
        fail("not on the screen: $selector (showing ${device.currentPackageName})")
        error("unreachable")
    }

    private fun assertNoCrash() {
        val crashes = shell("logcat -b crash -d").trim()
        assertTrue("the crash log is not empty:\n$crashes", crashes.isEmpty())
    }

    private fun shell(command: String): String = device.executeShellCommand(command)

    private companion object {
        const val APP = "com.commerceos.mobile"
        const val WAIT_MS = 20_000L
        const val CAMERA_MS = 5_000L
        const val SHOTS = "/data/local/tmp/smoke-screenshots"
        /** The emulator's 1080 px wide screen at 480 dpi is 360 dp wide. */
        const val DENSITY_360DP = 480
        /** A font size change recreates the activity. */
        const val SETTLE_MS = 2_000L
    }
}
