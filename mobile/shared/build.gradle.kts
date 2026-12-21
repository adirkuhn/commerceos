plugins {
    alias(libs.plugins.kotlin.multiplatform)
    alias(libs.plugins.android.kmp.library)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
}

// AppInfo.VERSION is the release tag's number on a tag build (CI sets
// ORG_GRADLE_PROJECT_appVersion=v1.2.3), else the version catalog's, so
// the Android app, the iOS app and the min_app_version check share one number.
val appVersion: String = providers.gradleProperty("appVersion").orNull
    ?.removePrefix("v")?.takeIf { it.isNotBlank() }
    ?.also { require(Regex("""\d+\.\d+\.\d+""").matches(it)) { "appVersion must look like 1.2.3, got $it" } }
    ?: libs.versions.app.version.get()
val generateAppInfo = tasks.register("generateAppInfo") {
    val out = layout.buildDirectory.dir("generated/appinfo")
    inputs.property("version", appVersion)
    outputs.dir(out)
    doLast {
        val file = out.get().file("com/commerceos/mobile/AppInfo.kt").asFile
        file.parentFile.mkdirs()
        file.writeText(
            "package com.commerceos.mobile\n\n" +
                "/** Generated from gradle/libs.versions.toml. */\n" +
                "object AppInfo {\n    const val VERSION = \"$appVersion\"\n}\n",
        )
    }
}

kotlin {
    jvmToolchain(21)

    android {
        namespace = "com.commerceos.mobile.shared"
        compileSdk {
            version = release(37) { minorApiLevel = 2 }
        }
        minSdk = 26
        withHostTest {}
    }

    listOf(iosArm64(), iosSimulatorArm64()).forEach { target ->
        target.binaries.framework {
            baseName = "Shared"
            isStatic = true
        }
    }

    compilerOptions {
        freeCompilerArgs.add("-Xexpect-actual-classes")
        optIn.addAll(
            "kotlin.io.encoding.ExperimentalEncodingApi",
            "kotlin.uuid.ExperimentalUuidApi",
            "kotlin.time.ExperimentalTime",
            "kotlinx.cinterop.ExperimentalForeignApi",
            "kotlinx.cinterop.BetaInteropApi",
            "androidx.compose.material3.ExperimentalMaterial3Api",
        )
    }

    sourceSets {
        commonMain {
            kotlin.srcDir(generateAppInfo)
            dependencies {
                api(libs.coroutines.core)
                implementation(libs.serialization.json)
                implementation(libs.kotlinx.io)
                implementation(libs.ktor.core)
                implementation(libs.sha2)
                api(libs.compose.runtime)
                implementation(libs.compose.foundation)
                implementation(libs.compose.ui)
                implementation(libs.compose.material3)
                implementation(libs.compose.icons)
            }
        }
        commonTest.dependencies {
            implementation(kotlin("test"))
            implementation(libs.coroutines.test)
            implementation(libs.ktor.mock)
        }
        androidMain.dependencies {
            implementation(libs.ktor.android)
            implementation(libs.activity.compose)
            implementation(libs.browser)
            implementation(libs.camera.camera2)
            implementation(libs.camera.lifecycle)
            implementation(libs.camera.view)
            implementation(libs.mlkit.barcode)
            implementation(libs.mlkit.document)
            implementation(libs.coroutines.play)
        }
        iosMain.dependencies {
            implementation(libs.ktor.darwin)
        }
    }
}

// CI picks a simulator the runner's Xcode has (-PiosSimulator=<udid>); locally Kotlin's default is used.
providers.gradleProperty("iosSimulator").orNull?.let { device ->
    kotlin.targets.withType<org.jetbrains.kotlin.gradle.plugin.mpp.KotlinNativeTargetWithSimulatorTests>().configureEach {
        testRuns.configureEach { deviceId = device }
    }
}
