package com.commerceos.mobile.ui

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import com.commerceos.mobile.app.Problem
import com.commerceos.mobile.app.Screen
import com.commerceos.mobile.i18n.Texts

/** The first screen: scan the admin's QR code or type the server address. */
@Composable
fun ConnectScreen(step: Screen.Connect, onConnect: (String) -> Unit, onScanned: (String) -> Unit) {
    val t = LocalTexts.current
    var address by rememberSaveable(step.input) { mutableStateOf(step.input) }
    var scanning by remember { mutableStateOf(false) }
    if (scanning) {
        QrScanner(onScanned = { scanning = false; onScanned(it) }, onCancel = { scanning = false })
        return
    }
    OnboardingPage(t.connectTitle, t.connectIntro) {
        Button(onClick = { scanning = true }, enabled = !step.busy, modifier = Modifier.fillMaxWidth()) {
            Text(t.connectScan)
        }
        OutlinedTextField(
            value = address,
            onValueChange = { address = it },
            label = { Text(t.connectAddress) },
            placeholder = { Text("api.example.com") },
            singleLine = true,
            isError = step.problem != null,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go, autoCorrectEnabled = false),
            keyboardActions = KeyboardActions(onGo = { onConnect(address) }),
            modifier = Modifier.fillMaxWidth(),
        )
        step.problem?.let { ProblemText(it.message(t, step.minVersion)) }
        if (step.busy) {
            CircularProgressIndicator()
        } else {
            OutlinedButton(onClick = { onConnect(address) }, enabled = address.isNotBlank(), modifier = Modifier.fillMaxWidth()) {
                Text(t.connectContinue)
            }
        }
    }
}

/** Sign in through the browser; there is no password on the phone. */
@Composable
fun LoginScreen(step: Screen.Login, onSignIn: () -> Unit, onChangeServer: () -> Unit) {
    val t = LocalTexts.current
    val shop = step.config.name.ifBlank { step.server.url.substringAfter("://") }
    OnboardingPage(t.loginTitle, t.loginIntro(shop)) {
        Text(step.server.url, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (!step.server.encrypted) ProblemText(t.notEncrypted)
        step.problem?.let { ProblemText(it.message(t, "")) }
        if (step.busy) {
            CircularProgressIndicator()
        } else {
            Button(onClick = onSignIn, modifier = Modifier.fillMaxWidth()) { Text(t.loginSignIn) }
        }
        TextButton(onClick = onChangeServer, enabled = !step.busy) { Text(t.loginChangeServer) }
    }
}

fun Problem.message(t: Texts, minVersion: String): String = when (this) {
    Problem.NotAnAddress -> t.connectNotAnAddress
    Problem.NotAppCode -> t.connectNotAppCode
    Problem.NotCommerceOS -> t.connectNotCommerceOS
    Problem.Unreachable -> t.connectUnreachable
    Problem.UpdateApp -> t.connectUpdateApp(minVersion)
    Problem.LoginFailed -> t.loginFailed
    Problem.LoginCancelled -> t.loginCancelled
    Problem.Revoked -> t.loginRevoked
}
