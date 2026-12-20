package com.commerceos.mobile.api

import com.commerceos.mobile.auth.Authenticator
import com.commerceos.mobile.connect.ServerAddress
import io.ktor.client.HttpClient
import io.ktor.client.request.delete
import io.ktor.client.request.forms.formData
import io.ktor.client.request.forms.submitFormWithBinaryData
import io.ktor.client.request.get
import io.ktor.client.request.header
import io.ktor.client.request.post
import io.ktor.client.request.request
import io.ktor.client.request.setBody
import io.ktor.client.statement.HttpResponse
import io.ktor.client.statement.bodyAsText
import io.ktor.http.ContentType
import io.ktor.http.Headers
import io.ktor.http.HttpHeaders
import io.ktor.http.HttpMethod
import io.ktor.http.HttpStatusCode
import io.ktor.http.encodeURLParameter
import io.ktor.http.content.TextContent
import io.ktor.http.isSuccess
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerialName
import kotlinx.serialization.json.JsonObject

/** The server answered with an error; [code] is its envelope code, such as DEVICE_REVOKED. */
open class ApiException(val status: Int, val code: String, message: String) : Exception(message)

/** The server did not answer as CommerceOS does (no envelope): not a CommerceOS server. */
class NotCommerceOS(status: Int) : ApiException(status, "NOT_COMMERCEOS", "Not a CommerceOS server")

/** This phone's device was revoked, its user removed, or it was never signed in: sign in again. */
class SignedOut : Exception("Signed out")

/** One file to send: a scanned page or a picked file. */
class Upload(val name: String, val contentType: String, val data: ByteArray)

/** The calls made before there is a session: they need no token. */
class PublicApi(private val http: HttpClient) {
    suspend fun config(server: ServerAddress): MobileConfig = data(http.get("${server.api}/mobile/config"))

    suspend fun exchange(server: ServerAddress, code: String, verifier: String): DeviceGrant =
        data(http.post("${server.api}/iam/devices/token") { jsonBody(json.encodeToString(Exchange.serializer(), Exchange(code, verifier))) })

    suspend fun session(server: ServerAddress, deviceToken: String): AccessGrant =
        data(http.post("${server.api}/iam/devices/session") { jsonBody(json.encodeToString(SessionRequest.serializer(), SessionRequest(deviceToken))) })
}

/**
 * The CommerceOS API as the signed-in device. Each call carries the access
 * token; a 401 gets a fresh one through the device token and is tried once more.
 */
class CommerceApi(private val http: HttpClient, private val server: ServerAddress, private val auth: Authenticator) {
    suspend fun today(): TodayQueue = data(authorized { fetch("/dashboard/today", it) })

    /** The packing queue's regular and frozen counts (the regular view carries both). */
    suspend fun packingCounts(): QueueCounts? =
        data<OrderQueue>(authorized { fetch("/packing-queue?view=regular&per_page=1", it) }).counts

    suspend fun myPermissions(): List<String> = data<Permissions>(authorized { fetch("/iam/me/permissions", it) }).permissions

    suspend fun modules(): List<ModuleState> = data(authorized { fetch("/settings/modules", it) })

    /** Starts one incoming document of [kind] holding every file. */
    suspend fun upload(kind: IncomingKind, files: List<Upload>): IncomingUpload {
        require(files.isNotEmpty()) { "nothing to upload" }
        val res = authorized { token ->
            http.submitFormWithBinaryData(
                url = "${server.api}/incoming-documents",
                formData = formData {
                    append("kind", kind.wire)
                    for (file in files) {
                        append(
                            "file",
                            file.data,
                            Headers.build {
                                append(HttpHeaders.ContentType, file.contentType)
                                append(HttpHeaders.ContentDisposition, "filename=\"${file.name.replace("\"", "")}\"")
                            },
                        )
                    }
                },
            ) { header(HttpHeaders.Authorization, "Bearer $token") }
        }
        val body = res.bodyAsText()
        if (!res.status.isSuccess()) throw errorOf(res.status.value, body)
        return json.decodeFromString(IncomingUpload.serializer(), body)
    }

    /** One page of the picking queue (see QueueQuery). */
    suspend fun pickingQueue(path: String): OrderQueue = data(authorized { fetch(path, it) })

    suspend fun salesOrder(id: String): SalesOrderDetail = data(authorized { fetch("/sales-orders/${segment(id)}", it) })

    suspend fun products(search: String, page: Int, perPage: Int): List<ProductItem> =
        data(authorized { fetch("/pms/products?page=$page&per_page=$perPage&search=${search.encodeURLParameter()}", it) })

    suspend fun product(id: String): ProductDetail = data(authorized { fetch("/pms/products/${segment(id)}", it) })

    /** A scanned code, looked up as it is: never anything else. */
    suspend fun lookupBarcode(code: String): ResolvedBarcode = data(authorized { fetch("/pms/skus/barcode-lookup/${segment(code)}", it) })

    suspend fun skuSummary(id: String): SkuSummary = data(authorized { fetch("/pms/skus/${segment(id)}", it) })

    /** The SKU's batches without the expired ones, and the general stock of each warehouse. */
    suspend fun batches(skuId: String): List<Batch> = data(authorized { fetch("/inventory/skus/${segment(skuId)}/batches?hide_expired=true", it) })

    suspend fun warehouses(): List<Warehouse> = data(authorized { fetch("/inventory/warehouses", it) })

    suspend fun closeToExpiry(window: Int?, page: Int = 1): CloseToExpiry =
        data(authorized { fetch("/inventory/batches/close-to-expiry?page=$page&per_page=100" + (window?.let { "&window=$it" } ?: ""), it) })

    /** Sends a write the app built (ApiRequest); the answer's text, or the server's error as an ApiException. */
    suspend fun send(call: ApiRequest): String {
        val res = authorized { token ->
            request(server.api + call.path) {
                method = HttpMethod.parse(call.method)
                header(HttpHeaders.Authorization, "Bearer $token")
                call.body?.let { jsonBody(it.toString()) }
            }
        }
        val body = res.bodyAsText()
        if (!res.status.isSuccess()) throw errorOf(res.status.value, body)
        return body
    }

    /** Revokes this phone's device on the server (signing out). */
    suspend fun revoke(deviceId: String) {
        val res = authorized { token -> http.delete("${server.api}/iam/devices/$deviceId") { header(HttpHeaders.Authorization, "Bearer $token") } }
        if (!res.status.isSuccess() && res.status != HttpStatusCode.NotFound) throw errorOf(res.status.value, res.bodyAsText())
    }

    private suspend fun fetch(path: String, token: String): HttpResponse =
        http.get(server.api + path) { header(HttpHeaders.Authorization, "Bearer $token") }

    private suspend fun authorized(send: suspend HttpClient.(token: String) -> HttpResponse): HttpResponse {
        val token = auth.token()
        val first = http.send(token)
        if (first.status != HttpStatusCode.Unauthorized) return first
        return http.send(auth.refresh(stale = token))
    }
}

/** One id or code as a single path segment, whatever it holds. */
internal fun segment(value: String): String = value.encodeURLParameter()

/** A write to the API: built by the app's pure request functions, sent by CommerceApi.send. */
data class ApiRequest(val method: String, val path: String, val body: JsonObject? = null)

private fun io.ktor.client.request.HttpRequestBuilder.jsonBody(text: String) = setBody(TextContent(text, ContentType.Application.Json))

internal suspend inline fun <reified T> data(res: HttpResponse): T {
    val body = res.bodyAsText()
    if (!res.status.isSuccess()) throw errorOf(res.status.value, body)
    val envelope = try {
        json.decodeFromString<Envelope<T>>(body)
    } catch (_: Exception) {
        throw NotCommerceOS(res.status.value)
    }
    return envelope.data ?: throw ApiException(res.status.value, envelope.error?.code ?: "NO_DATA", envelope.error?.message ?: "No data")
}

internal fun errorOf(status: Int, body: String): ApiException {
    val error = try {
        json.decodeFromString<Envelope<kotlinx.serialization.json.JsonElement>>(body).error
    } catch (_: Exception) {
        return if (status == 404) NotCommerceOS(status) else ApiException(status, "HTTP_$status", "HTTP $status")
    }
    return ApiException(status, error?.code.orEmpty().ifEmpty { "HTTP_$status" }, error?.message.orEmpty().ifEmpty { "HTTP $status" })
}

@Serializable private data class Exchange(val code: String, @SerialName("code_verifier") val codeVerifier: String)
@Serializable private data class SessionRequest(@SerialName("device_token") val deviceToken: String)
