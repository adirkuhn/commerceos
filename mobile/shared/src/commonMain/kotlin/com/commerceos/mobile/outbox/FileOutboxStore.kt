package com.commerceos.mobile.outbox

import com.commerceos.mobile.api.IncomingKind
import com.commerceos.mobile.api.Upload
import kotlinx.io.buffered
import kotlinx.io.files.Path
import kotlinx.io.files.SystemFileSystem
import kotlinx.io.readByteArray
import kotlinx.io.writeString
import kotlin.time.Clock
import kotlin.uuid.Uuid

/**
 * Keeps waiting uploads as folders in [dir]: one per upload, named so they
 * sort oldest first, holding the kind and the numbered files. An upload is
 * written under a temporary name and renamed when complete, so a half-saved
 * one is never sent.
 */
class FileOutboxStore(private val dir: Path, private val now: () -> Long = { Clock.System.now().toEpochMilliseconds() }) : OutboxStore {
    private val fs = SystemFileSystem

    override suspend fun add(kind: IncomingKind, files: List<Upload>) {
        fs.createDirectories(dir)
        val name = now().toString().padStart(15, '0') + "-" + Uuid.random().toHexString()
        val tmp = Path(dir, TMP + name)
        fs.createDirectories(tmp)
        write(Path(tmp, KIND)) { it.writeString(kind.wire) }
        files.forEachIndexed { i, file ->
            val index = i.toString().padStart(2, '0')
            write(Path(tmp, "$index-${safe(file.name)}")) { it.write(file.data) }
            write(Path(tmp, "$index$TYPE")) { it.writeString(file.contentType) }
        }
        fs.atomicMove(tmp, Path(dir, name))
    }

    override suspend fun pending(): List<QueuedUpload> {
        if (!fs.exists(dir)) return emptyList()
        return fs.list(dir)
            .filter { fs.metadataOrNull(it)?.isDirectory == true && !it.name.startsWith(TMP) }
            .sortedBy { it.name }
            .mapNotNull { folder ->
                val kindFile = Path(folder, KIND)
                if (!fs.exists(kindFile)) return@mapNotNull null
                val kind = IncomingKind.of(read(kindFile).decodeToString())
                val files = fs.list(folder)
                    .filter { it.name != KIND && !TYPE_FILE.matches(it.name) }
                    .sortedBy { it.name }
                    .map { file ->
                        val index = file.name.substringBefore('-')
                        val typeFile = Path(folder, "$index$TYPE")
                        val type = if (fs.exists(typeFile)) read(typeFile).decodeToString() else "application/octet-stream"
                        Upload(file.name.substringAfter('-'), type, read(file))
                    }
                QueuedUpload(folder.name, kind, files)
            }
    }

    override suspend fun remove(id: String) {
        deleteTree(Path(dir, id))
    }

    private fun deleteTree(path: Path) {
        if (!fs.exists(path)) return
        if (fs.metadataOrNull(path)?.isDirectory == true) fs.list(path).forEach(::deleteTree)
        fs.delete(path)
    }

    private fun write(path: Path, block: (kotlinx.io.Sink) -> Unit) {
        fs.sink(path).buffered().use(block)
    }

    private fun read(path: Path): ByteArray = fs.source(path).buffered().use { it.readByteArray() }

    /** A file name without path separators, so it stays inside its folder. */
    private fun safe(name: String) = name.replace('/', '_').replace('\\', '_').ifBlank { "file" }

    private companion object {
        const val TMP = "tmp-"
        const val KIND = "kind"
        const val TYPE = ".type"
        val TYPE_FILE = Regex("\\d+\\.type")
    }
}
