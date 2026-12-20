package com.commerceos.mobile.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import com.commerceos.mobile.app.AppModel
import com.commerceos.mobile.app.Screen
import com.commerceos.mobile.i18n.textsFor
import com.commerceos.mobile.platform.systemLanguage
import kotlinx.coroutines.launch

/** Connect, sign in, then the shop's day. */
@Composable
fun App(model: AppModel) {
    val texts = remember { textsFor(systemLanguage()) }
    val screen by model.screen.collectAsState()
    val scope = rememberCoroutineScope()
    val browser = rememberBrowser(onRedirect = model::open)
    CompositionLocalProvider(LocalTexts provides texts) {
        CommerceTheme {
            Surface(color = MaterialTheme.colorScheme.background, modifier = Modifier.fillMaxSize()) {
                when (val s = screen) {
                    Screen.Starting -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                    is Screen.Connect -> ConnectScreen(s, onConnect = { model.connect(it) }, onScanned = model::scanned)
                    is Screen.Login -> LoginScreen(
                        s,
                        onSignIn = { scope.launch { model.startSignIn()?.let(browser) } },
                        onChangeServer = model::changeServer,
                    )
                    is Screen.Home -> HomeScreen(model, s)
                }
            }
        }
    }
}
