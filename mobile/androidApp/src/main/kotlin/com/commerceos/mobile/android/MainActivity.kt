package com.commerceos.mobile.android

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import com.commerceos.mobile.ui.App

class MainActivity : ComponentActivity() {
    private val model get() = (application as CommerceOSApplication).model

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) openLink(intent)
        setContent { App(model) }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        openLink(intent)
    }

    /** commerceos://connect from a scanned QR code, or commerceos://auth back from the browser login. */
    private fun openLink(intent: Intent?) {
        intent?.data?.takeIf { it.scheme == "commerceos" }?.let { model.open(it.toString()) }
    }
}
