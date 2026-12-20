package com.commerceos.mobile.smoke

import android.content.Intent
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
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
 * camera starts), typing a server address, the browser login, the home
 * screen and Incoming. Any crash on the phone fails it.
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
        // A fresh emulator may show "System UI isn't responding" over the app;
        // crashes are still caught from the crash log.
        shell("settings put global hide_error_dialogs 1")
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun connectScanSignInAndOpenIncoming() {
        launch()

        // Connect → the QR scanner: the camera starts, then close it.
        find(By.text("Scan QR code")).click()
        find(By.desc("Close"))
        // The camera and the frame analysis get going.
        Thread.sleep(CAMERA_MS)
        assertNoCrash()
        find(By.desc("Close")).click()

        // Type the address of the fake server.
        find(By.clazz("android.widget.EditText")).text = base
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

        // Incoming: further down the home screen. Open the file picker and come back.
        val upload = scrollTo(By.text("Upload file"))
        assertTrue(device.hasObject(By.text("Take photo")))
        upload.click()
        device.wait(Until.gone(By.pkg(APP).depth(0)), WAIT_MS)
        device.pressBack()
        find(By.text("Upload file"))
        assertEquals(APP, device.currentPackageName)

        assertNoCrash()
    }

    private fun launch() {
        val context = instrumentation.context
        val intent = context.packageManager.getLaunchIntentForPackage(APP) ?: error("$APP is not installed")
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)
        context.startActivity(intent)
        find(By.pkg(APP).depth(0))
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

    private fun scrollTo(selector: BySelector): UiObject2 {
        repeat(6) {
            device.findObject(selector)?.let { return it }
            device.swipe(device.displayWidth / 2, device.displayHeight * 3 / 4, device.displayWidth / 2, device.displayHeight / 4, 20)
            device.waitForIdle()
        }
        return find(selector)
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
    }
}
