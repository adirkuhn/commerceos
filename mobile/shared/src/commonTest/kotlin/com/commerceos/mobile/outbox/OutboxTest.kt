package com.commerceos.mobile.outbox

import com.commerceos.mobile.api.ApiException
import com.commerceos.mobile.api.IncomingKind
import com.commerceos.mobile.api.SignedOut
import com.commerceos.mobile.api.Upload
import kotlinx.coroutines.test.runTest
import kotlinx.io.IOException
import kotlinx.io.files.Path
import kotlinx.io.files.SystemFileSystem
import kotlinx.io.files.SystemTemporaryDirectory
import kotlin.random.Random
import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals

class OutboxTest {
    private val dir = Path(SystemTemporaryDirectory, "outbox-test-" + Random.nextLong().toULong())
    private var clock = 1_000L
    private val store = FileOutboxStore(dir) { clock++ }
    private val outbox = Outbox(store)

    private fun page(name: String, text: String = name) = Upload(name, "image/jpeg", text.encodeToByteArray())

    @AfterTest
    fun cleanUp() = deleteTree(dir)

    private fun deleteTree(path: Path) {
        if (!SystemFileSystem.exists(path)) return
        if (SystemFileSystem.metadataOrNull(path)?.isDirectory == true) SystemFileSystem.list(path).forEach(::deleteTree)
        SystemFileSystem.delete(path)
    }

    @Test
    fun keepsUploadsOnDiskOldestFirst() = runTest {
        outbox.add(IncomingKind.Receipt, listOf(page("receipt.jpg", "one"), page("receipt-2.jpg", "two")))
        outbox.add(IncomingKind.PurchaseInvoice, listOf(Upload("invoice.pdf", "application/pdf", byteArrayOf(1, 2, 3))))

        // A new store on the same folder, as after the app was closed.
        val pending = FileOutboxStore(dir).pending()

        assertEquals(2, pending.size)
        assertEquals(IncomingKind.Receipt, pending[0].kind)
        assertEquals(listOf("receipt.jpg", "receipt-2.jpg"), pending[0].files.map { it.name })
        assertEquals("two", pending[0].files[1].data.decodeToString())
        assertEquals(IncomingKind.PurchaseInvoice, pending[1].kind)
        assertEquals("application/pdf", pending[1].files[0].contentType)
        assertContentEquals(byteArrayOf(1, 2, 3), pending[1].files[0].data)
    }

    @Test
    fun nothingToSendIsNotSaved() = runTest {
        outbox.add(IncomingKind.Receipt, emptyList())
        assertEquals(0, outbox.pendingCount())
    }

    @Test
    fun sentUploadsLeaveTheOutbox() = runTest {
        outbox.add(IncomingKind.Receipt, listOf(page("a.jpg")))
        outbox.add(IncomingKind.Receipt, listOf(page("b.jpg")))
        val sent = mutableListOf<String>()

        val result = outbox.send { _, files -> sent += files.single().name }

        assertEquals(Delivery.Done(sent = 2, refused = 0), result)
        assertEquals(listOf("a.jpg", "b.jpg"), sent)
        assertEquals(0, outbox.pendingCount())
    }

    @Test
    fun anUnreachableServerKeepsEverythingForLater() = runTest {
        outbox.add(IncomingKind.Receipt, listOf(page("a.jpg")))
        outbox.add(IncomingKind.Receipt, listOf(page("b.jpg")))

        assertEquals(Delivery.Retry, outbox.send { _, _ -> throw IOException("offline") })
        assertEquals(2, outbox.pendingCount())
    }

    @Test
    fun aServerErrorIsTriedAgainButARefusalIsDropped() = runTest {
        outbox.add(IncomingKind.Receipt, listOf(page("wrong.exe")))
        outbox.add(IncomingKind.Receipt, listOf(page("b.jpg")))

        var calls = 0
        val result = outbox.send { _, files ->
            calls++
            if (files.single().name == "wrong.exe") throw ApiException(422, "INCOMING_FILE_TYPE", "not allowed")
            throw ApiException(502, "HTTP_502", "bad gateway")
        }

        assertEquals(Delivery.Retry, result)
        assertEquals(2, calls)
        assertEquals(listOf("b.jpg"), store.pending().map { it.files.single().name })
    }

    @Test
    fun aRefusalIsCounted() = runTest {
        outbox.add(IncomingKind.Receipt, listOf(page("big.jpg")))
        assertEquals(Delivery.Done(sent = 0, refused = 1), outbox.send { _, _ -> throw ApiException(413, "TOO_LARGE", "too large") })
    }

    @Test
    fun signedOutKeepsTheUploadsForTheNextSignIn() = runTest {
        outbox.add(IncomingKind.Receipt, listOf(page("a.jpg")))
        assertEquals(Delivery.SignedOut, outbox.send { _, _ -> throw SignedOut() })
        assertEquals(1, outbox.pendingCount())
    }

    @Test
    fun aHalfSavedUploadIsNeverSent() = runTest {
        SystemFileSystem.createDirectories(Path(dir, "tmp-000000000000001-x"))
        assertEquals(0, outbox.pendingCount())
        SystemFileSystem.delete(Path(dir, "tmp-000000000000001-x"))
    }
}
